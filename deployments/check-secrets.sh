#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
secrets_dir="${INFRAVEY_SECRETS_DIR:-${script_dir}/secrets}"

required_files=(
  "db-password"
  "setup-token"
  "agent-ca.key"
  "agent-ca.crt"
  "tls-ca.crt"
  "server.key"
  "server.crt"
)

missing=()
empty=()

for name in "${required_files[@]}"; do
  path="${secrets_dir}/${name}"
  if [[ ! -e "$path" ]]; then
    missing+=("$name")
  elif [[ ! -s "$path" ]]; then
    empty+=("$name")
  fi
done

if [[ ${#missing[@]} -gt 0 || ${#empty[@]} -gt 0 ]]; then
  echo "error: InfraVey deployment secrets/certs are not ready in ${secrets_dir}." >&2
  if [[ ${#missing[@]} -gt 0 ]]; then
    echo "  Missing: ${missing[*]}" >&2
  fi
  if [[ ${#empty[@]} -gt 0 ]]; then
    echo "  Empty:   ${empty[*]}" >&2
  fi
  echo "Run 'make init' (or './deployments/init.sh') first to generate local credentials." >&2
  exit 1
fi
