#!/usr/bin/env bash
# Measures the agent's own resource use against a real Core: CPU time, resident
# memory, threads and bytes on its Core connection, after a warm-up.
#
#   INFRAVEY_E2E_DATABASE_URL=postgres://user@host/db scripts/bench-agent.sh [seconds]
#
# Like scripts/e2e.sh it creates and drops its own scratch database; point it
# only at a disposable PostgreSQL. Results depend on the host; compare runs on
# the same machine.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
admin_url=${INFRAVEY_E2E_DATABASE_URL:?set INFRAVEY_E2E_DATABASE_URL to a disposable PostgreSQL}
duration=${1:-300}
warmup=15
work=$(mktemp -d)
pids=()
db="infravey_bench_$(od -An -N6 -tx1 /dev/urandom | tr -d ' \n')"
# shellcheck disable=SC2317,SC2329  # invoked through the EXIT trap
cleanup() {
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; wait "$p" 2>/dev/null || true; done
  psql "$admin_url" -qc "DROP DATABASE IF EXISTS $db WITH (FORCE)" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

http_port=${BENCH_CORE_HTTP_PORT:-18280} grpc_port=${BENCH_CORE_GRPC_PORT:-19643}
cd "$root"
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$work/infravey-agent" ./agent
go build -o "$work/infravey-core" ./core/cmd/infravey
./deployments/init.sh --dir "$work/secrets" >/dev/null
psql "$admin_url" -qc "CREATE DATABASE $db"
db_url=$(node -e 'const u = new URL(process.argv[1]); u.pathname = "/" + process.argv[2]; console.log(u.href)' "$admin_url" "$db")

front_port=${BENCH_FRONT_PORT:-18643}
base="https://localhost:$front_port"
INFRAVEY_DATABASE_URL="$db_url" INFRAVEY_PUBLIC_ORIGIN="$base" \
  INFRAVEY_HTTP_ADDR="127.0.0.1:$http_port" INFRAVEY_GRPC_ADDR="127.0.0.1:$grpc_port" \
  INFRAVEY_SETUP_TOKEN_FILE="$work/secrets/setup-token" \
  INFRAVEY_TLS_CERT_FILE="$work/secrets/server.crt" INFRAVEY_TLS_KEY_FILE="$work/secrets/server.key" \
  INFRAVEY_AGENT_CA_CERT_FILE="$work/secrets/agent-ca.crt" INFRAVEY_AGENT_CA_KEY_FILE="$work/secrets/agent-ca.key" \
  "$work/infravey-core" >"$work/core.log" 2>&1 &
core_pid=$!
pids+=("$core_pid")
# HTTPS front for the browser API (session cookies are Secure) and enrollment.
node "$root/apps/web/e2e/tls-front.mjs" "$front_port" "$http_port" "$work/secrets/server.crt" "$work/secrets/server.key" &
pids+=("$!")

api() { curl -fsS --cacert "$work/secrets/tls-ca.crt" -H "Origin: $base" -H 'Content-Type: application/json' -b "$work/cookies" -c "$work/cookies" "$@"; }
for _ in $(seq 1 80); do api "$base/api/v1/setup" >/dev/null 2>&1 && break; sleep 0.25; done
python3 -I -c 'import json,sys;print(json.dumps({"email":"bench@example.invalid","password":"bench-only-password","setup_token":open(sys.argv[1]).read().strip()}))' \
  "$work/secrets/setup-token" | api --data-binary @- "$base/api/v1/setup"
api --data '{"email":"bench@example.invalid","password":"bench-only-password"}' "$base/api/v1/auth/login"
(umask 077; api --data '{"name":"bench"}' "$base/api/v1/agents/enrollment-tokens" |
  python3 -I -c 'import json,sys;print(json.load(sys.stdin)["token"])' >"$work/token")
mkdir -m 0700 "$work/state"
"$work/infravey-agent" enroll --server "$base" --ca "$work/secrets/tls-ca.crt" --token-file "$work/token" --state-dir "$work/state" >/dev/null

INFRAVEY_AGENT_ADDRESS="localhost:$grpc_port" INFRAVEY_AGENT_CA="$work/secrets/tls-ca.crt" INFRAVEY_AGENT_STATE_DIR="$work/state" \
  "$work/infravey-agent" run >"$work/agent.log" 2>&1 &
agent_pid=$!
pids+=("$agent_pid")

tick=$(getconf CLK_TCK)
die() { echo "bench: $*" >&2; exit 1; }
# Each collector fails loudly instead of printing a 0 that would read as a
# measurement (AGENTS.md: a collection failure is never reported as 0).
cpu_ticks() {
  local v
  v=$(awk '{print $14 + $15}' "/proc/$1/stat") || die "cannot read CPU time of pid $1"
  [[ $v =~ ^[0-9]+$ ]] || die "unexpected CPU time for pid $1: $v"
  echo "$v"
}
status_kb() {
  local v
  v=$(awk -v k="$2:" '$1 == k {print $2}' "/proc/$1/status") || die "cannot read /proc/$1/status"
  [[ $v =~ ^[0-9]+$ ]] || die "no $2 in /proc/$1/status"
  echo "$v"
}
# Bytes on the agent's single connection to Core, from the kernel's TCP_INFO:
# "<local port> <bytes_sent> <bytes_received>". Fails when ss fails, when the
# counters are missing, or when there is not exactly one connection.
conn_bytes() {
  local out line
  out=$(ss -tinH state established "( dport = :$grpc_port )") || die "ss failed; is iproute2 installed?"
  line=$(awk '
    NF == 0 { next }
    $0 ~ /^[[:space:]]/ { if (port != "" && match($0, /bytes_sent:[0-9]+/)) s = substr($0, RSTART + 11, RLENGTH - 11)
                          if (port != "" && match($0, /bytes_received:[0-9]+/)) r = substr($0, RSTART + 15, RLENGTH - 15); next }
    { n++; port = $3; sub(/.*:/, "", port) }
    END { if (n == 1 && s != "" && r != "") print port, s, r; else print "invalid", n + 0 }' <<<"$out")
  [[ $line =~ ^[0-9]+\ [0-9]+\ [0-9]+$ ]] || die "need exactly one agent connection with TCP byte counters (got: $line)"
  echo "$line"
}

sleep "$warmup"
kill -0 "$agent_pid" 2>/dev/null || { cat "$work/agent.log"; die "agent exited during warm-up"; }
a0=$(cpu_ticks "$agent_pid")
c0=$(cpu_ticks "$core_pid")
conn0=$(conn_bytes)  # an assignment, so a failure stops the script under set -e
read -r port0 sent0 recv0 <<<"$conn0"
rss_max=0
for _ in $(seq 1 "$duration"); do
  sleep 1
  rss=$(status_kb "$agent_pid" VmRSS)
  if [ "$rss" -gt "$rss_max" ]; then rss_max=$rss; fi
done
a1=$(cpu_ticks "$agent_pid")
c1=$(cpu_ticks "$core_pid")
conn1=$(conn_bytes)
read -r port1 sent1 recv1 <<<"$conn1"
# A reconnect resets the counters; the difference would not be the window's traffic.
[ "$port0" = "$port1" ] || die "agent reconnected during the window (local port $port0 -> $port1); rerun"
threads=$(status_kb "$agent_pid" Threads)
samples=$(psql "$db_url" -Atqc "SELECT count(*) FROM metrics_raw WHERE recorded_at > now() - make_interval(secs => $duration)")
size=$(stat -c %s "$work/infravey-agent")

# VmHWM is not reported: recent kernels update RSS counters lazily, so it can
# read below a VmRSS sample taken earlier. The 1 s VmRSS maximum is used instead.
python3 -I - "$duration" "$tick" "$a0" "$a1" "$c0" "$c1" "$rss_max" \
  "$threads" "$sent0" "$sent1" "$recv0" "$recv1" "$samples" "$size" <<'EOF'
import sys
d, tick, a0, a1, c0, c1, rss, threads, s0, s1, r0, r1, samples, size = (float(x) for x in sys.argv[1:])
pct = lambda t0, t1: 100 * (t1 - t0) / tick / d
print(f"window                 {d:.0f} s after warm-up, {samples:.0f} samples stored")
print(f"agent CPU              {pct(a0, a1):.3f} % of one core (avg)")
print(f"agent RSS              {rss / 1024:.1f} MiB max (sampled every 1 s)")
print(f"agent threads          {threads:.0f}")
print(f"agent -> Core          {(s1 - s0) / d:.0f} B/s ({(s1 - s0) / d * 86400 / 2**20:.1f} MiB/day), TCP payload incl. TLS records, excl. IP/TCP headers")
print(f"Core -> agent          {(r1 - r0) / d:.0f} B/s")
print(f"agent binary           {size / 2**20:.1f} MiB (static, stripped)")
print(f"Core CPU for 1 agent   {pct(c0, c1):.3f} % of one core (avg, incl. rollups)")
EOF
