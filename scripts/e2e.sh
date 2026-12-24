#!/usr/bin/env bash
#
# Runs the end-to-end suite (Playwright) against a stack this script starts and
# stops: the API with its workers in one process, and the production build of the
# web application. PostgreSQL must already be running and .env must exist
# (`make env`). The suite bids, pays and signs people up, so it has a database and a
# file store of its own, recreated with fresh demo data at every run. The development
# database is not touched.
#
#   scripts/e2e.sh                    the whole suite
#   scripts/e2e.sh e2e/home.spec.ts   arguments go to Playwright
#
#   E2E_DATABASE_URL      the database to recreate
#                         (default: alder_e2e on the local server)
#   WEB_DIR               the web application (default: web)
#   API_URL               where the API will listen, with its port
#                         (default: http://127.0.0.1:8080)
#   PLAYWRIGHT_BASE_URL   where the web application will listen
#                         (default: http://localhost:3000)
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

web_dir="${WEB_DIR:-web}"
api_url="${API_URL:-http://127.0.0.1:8080}"
web_url="${PLAYWRIGHT_BASE_URL:-http://localhost:3000}"
logs=var/e2e
alder=bin/alder
export DATABASE_URL="${E2E_DATABASE_URL:-postgres://alder:alder_local_only@127.0.0.1:5432/alder_e2e?sslmode=disable}"
export STORAGE_FS_ROOT="$PWD/$logs/storage"
# The suite signs in through the demo accounts and uses the pages below /dev.
export APP_ENV=local DEMO_MODE=true
# Both servers listen where the two addresses above say, and know each other by them.
web_port="${web_url##*:}"
export HTTP_ADDR=":${api_url##*:}"
export API_PUBLIC_URL="$api_url" PUBLIC_WEB_ORIGIN="$web_url"
export API_INTERNAL_URL="$api_url" NEXT_PUBLIC_SITE_URL="$web_url"

if [[ ! -f "$web_dir/package.json" ]]; then
  echo "e2e: there is no web application in $web_dir/" >&2
  exit 1
fi

mkdir -p "$logs"
api_pid=""
web_pid=""

# Stops only what this script started.
cleanup() {
  local status=$?
  for pid in "$web_pid" "$api_pid"; do
    if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
      wait "$pid" 2>/dev/null || true
    fi
  done
  if [[ $status -ne 0 ]]; then
    echo "e2e: failed; the logs are in $logs/" >&2
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

# wait_for <name> <url> <pid> <seconds>: until the URL answers, the process dies or
# time runs out.
wait_for() {
  local name=$1 url=$2 pid=$3 remaining=$4
  until curl --silent --fail --output /dev/null --max-time 2 "$url"; do
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "e2e: $name exited before it was ready" >&2
      return 1
    fi
    if (( remaining-- <= 0 )); then
      echo "e2e: $name did not answer at $url in time" >&2
      return 1
    fi
    sleep 1
  done
}

echo "e2e: building the API"
go build -o "$alder" ./cmd/alder

echo "e2e: preparing the database"
"$alder" seed -reset >"$logs/seed.log"

echo "e2e: starting the API at $api_url"
RUN_WORKERS_IN_API=true "$alder" api 2>"$logs/api.log" &
api_pid=$!
wait_for "the API" "$api_url/readyz" "$api_pid" 60

echo "e2e: building and starting the web application at $web_url"
pnpm --dir "$web_dir" build >"$logs/web-build.log" 2>&1
# Started without a package-manager wrapper, so that the process this script stops
# is the server itself.
(cd "$web_dir" && exec node_modules/.bin/next start -p "$web_port") >"$logs/web.log" 2>&1 &
web_pid=$!
wait_for "the web application" "$web_url" "$web_pid" 120

echo "e2e: running Playwright"
PLAYWRIGHT_BASE_URL="$web_url" pnpm --dir "$web_dir" e2e "$@"
