#!/usr/bin/env bash
# Browser E2E against a real stack: Core, standalone Web behind a TLS front,
# and a real Agent that the tests enroll, start and stop.
#
#   INFRAVEY_E2E_DATABASE_URL=postgres://user@host/db scripts/e2e.sh [playwright args]
#
# The URL's role must be able to CREATE DATABASE; the suite creates and drops
# its own scratch database. Never point it at a production server.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
admin_url=${INFRAVEY_E2E_DATABASE_URL:?set INFRAVEY_E2E_DATABASE_URL to a disposable PostgreSQL}
work=$(mktemp -d)
pids=()
db="infravey_e2e_$(od -An -N6 -tx1 /dev/urandom | tr -d ' \n')"
# shellcheck disable=SC2317,SC2329  # invoked through the EXIT trap
cleanup() {
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; wait "$p" 2>/dev/null || true; done
  psql "$admin_url" -qc "DROP DATABASE IF EXISTS $db WITH (FORCE)" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

http_port=${E2E_CORE_HTTP_PORT:-18180} grpc_port=${E2E_CORE_GRPC_PORT:-19543}
web_port=${E2E_WEB_PORT:-13100} front_port=${E2E_FRONT_PORT:-18543}
base="https://localhost:$front_port"

cd "$root"
go build -o "$work/infravey-core" ./core/cmd/infravey
go build -o "$work/infravey-agent" ./agent
./deployments/init.sh --dir "$work/secrets" >/dev/null
psql "$admin_url" -qc "CREATE DATABASE $db"
db_url=$(node -e 'const u = new URL(process.argv[1]); u.pathname = "/" + process.argv[2]; console.log(u.href)' "$admin_url" "$db")

web=apps/web/.next/standalone
[ -f "$web/server.js" ] || { echo "build the web app first: (cd apps/web && npm run build)" >&2; exit 1; }
rm -rf "$web/.next/static" && cp -r apps/web/.next/static "$web/.next/static"

INFRAVEY_DATABASE_URL="$db_url" INFRAVEY_PUBLIC_ORIGIN="$base" \
  INFRAVEY_HTTP_ADDR="127.0.0.1:$http_port" INFRAVEY_GRPC_ADDR="127.0.0.1:$grpc_port" \
  INFRAVEY_SETUP_TOKEN_FILE="$work/secrets/setup-token" \
  INFRAVEY_TLS_CERT_FILE="$work/secrets/server.crt" INFRAVEY_TLS_KEY_FILE="$work/secrets/server.key" \
  INFRAVEY_AGENT_CA_CERT_FILE="$work/secrets/agent-ca.crt" INFRAVEY_AGENT_CA_KEY_FILE="$work/secrets/agent-ca.key" \
  "$work/infravey-core" >"$work/core.log" 2>&1 &
pids+=("$!")
PORT="$web_port" HOSTNAME=127.0.0.1 CORE_INTERNAL_URL="http://127.0.0.1:$http_port" NEXT_TELEMETRY_DISABLED=1 \
  node "$web/server.js" >"$work/web.log" 2>&1 &
pids+=("$!")
node apps/web/e2e/tls-front.mjs "$front_port" "$web_port" "$work/secrets/server.crt" "$work/secrets/server.key" >"$work/front.log" 2>&1 &
pids+=("$!")
for _ in $(seq 1 80); do
  curl -fsS --cacert "$work/secrets/tls-ca.crt" "$base/api/v1/setup" >/dev/null 2>&1 && break
  sleep 0.25
done

status=0
(cd apps/web && E2E_BASE_URL="$base" E2E_WORK_DIR="$work" E2E_AGENT_BIN="$work/infravey-agent" \
  E2E_AGENT_ADDRESS="localhost:$grpc_port" E2E_TLS_CA="$work/secrets/tls-ca.crt" \
  E2E_SETUP_TOKEN_FILE="$work/secrets/setup-token" npx playwright test "$@") || status=$?
if [ "$status" -ne 0 ]; then
  for f in core web front; do echo "--- $f.log (tail)"; tail -n 40 "$work/$f.log"; done
fi
exit "$status"
