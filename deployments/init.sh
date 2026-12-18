#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: deployments/init.sh [--tls-names "host1 192.0.2.10"] [--dir deployments/secrets] [--days 825]

Generates missing local secrets and certificates for InfraVey without overwriting existing files:
  - db-password       Random hex database password
  - setup-token       Random hex initial-setup token
  - agent-ca.key/crt  Internal CA for agent client certificates
  - tls-ca.key/crt    Local TLS CA for server certificates
  - server.key/crt    Server TLS certificate signed by tls-ca (default SANs: localhost, 127.0.0.1, ::1)

Pass extra DNS names or IP addresses (space- or comma-separated) via --tls-names or INFRAVEY_TLS_NAMES.
To rotate credentials or SANs intentionally, remove the target files first (or all files in the secrets dir).
EOF
}

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
secrets_dir="${INFRAVEY_SECRETS_DIR:-${script_dir}/secrets}"
tls_names="${INFRAVEY_TLS_NAMES:-}"
days=825

while [[ $# -gt 0 ]]; do
  case "$1" in
    --tls-names)
      if [[ $# -lt 2 ]]; then
        echo "error: --tls-names requires a value" >&2
        exit 2
      fi
      tls_names="$2"
      shift 2
      ;;
    --dir)
      if [[ $# -lt 2 ]]; then
        echo "error: --dir requires a value" >&2
        exit 2
      fi
      secrets_dir="$2"
      shift 2
      ;;
    --days)
      if [[ $# -lt 2 ]]; then
        echo "error: --days requires a value" >&2
        exit 2
      fi
      days="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown argument '$1'" >&2
      usage >&2
      exit 2
      ;;
  esac
done

for cmd in openssl awk tr grep; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    echo "error: required command '$cmd' not found in PATH" >&2
    exit 1
  fi
done

if ! [[ "$days" =~ ^[0-9]+$ ]] || [[ "$days" -lt 1 ]]; then
  echo "error: --days must be a positive integer (got '$days')" >&2
  exit 2
fi

umask 077
mkdir -p "$secrets_dir"
chmod 700 "$secrets_dir"

tmp_dir=""
cleanup() {
  if [[ -n "$tmp_dir" && -d "$tmp_dir" ]]; then
    rm -rf "$tmp_dir"
  fi
}
trap cleanup EXIT
tmp_dir="$(mktemp -d "${secrets_dir}/.init.XXXXXX")"

created=()
kept=()

require_pair_consistent() {
  local name="$1" key="$2" cert="$3"
  if [[ -e "$key" && ! -e "$cert" ]] || [[ ! -e "$key" && -e "$cert" ]]; then
    echo "error: partial ${name} keypair in ${secrets_dir} (only one of $(basename "$key"), $(basename "$cert") exists); remove or restore the pair before re-running" >&2
    exit 1
  fi
}

check_nonempty() {
  local path="$1"
  if [[ -e "$path" && ! -s "$path" ]]; then
    echo "error: existing file '${path}' is empty; remove it and re-run" >&2
    exit 1
  fi
}

generate_secret_file() {
  local name="$1" path="$2" bytes="$3"
  if [[ -e "$path" ]]; then
    check_nonempty "$path"
    kept+=("$name")
    return 0
  fi
  openssl rand -hex "$bytes" > "${tmp_dir}/${name}"
  chmod 600 "${tmp_dir}/${name}"
  mv -n "${tmp_dir}/${name}" "$path"
  created+=("$name")
}

generate_ca() {
  local label="$1" cn="$2" key_path="$3" cert_path="$4"
  require_pair_consistent "$label" "$key_path" "$cert_path"
  if [[ -e "$key_path" ]]; then
    check_nonempty "$key_path"
    check_nonempty "$cert_path"
    kept+=("$(basename "$key_path")" "$(basename "$cert_path")")
    return 0
  fi

  local ext="${tmp_dir}/${label}.ext"
  cat > "$ext" <<'EOF'
[req]
distinguished_name = dn
x509_extensions = v3_ca
prompt = no

[dn]
CN = CA_CN_PLACEHOLDER

[v3_ca]
subjectKeyIdentifier = hash
authorityKeyIdentifier = keyid:always,issuer
basicConstraints = critical, CA:true, pathlen:0
keyUsage = critical, digitalSignature, cRLSign, keyCertSign
EOF
  sed -i "s/CA_CN_PLACEHOLDER/${cn}/" "$ext"

  openssl ecparam -name prime256v1 -genkey -noout -out "${tmp_dir}/${label}.key" 2>/dev/null
  chmod 600 "${tmp_dir}/${label}.key"
  openssl req -new -x509 -sha256 -days 3650 -key "${tmp_dir}/${label}.key" -config "$ext" -out "${tmp_dir}/${label}.crt"
  chmod 644 "${tmp_dir}/${label}.crt"

  mv -n "${tmp_dir}/${label}.key" "$key_path"
  mv -n "${tmp_dir}/${label}.crt" "$cert_path"
  created+=("$(basename "$key_path")" "$(basename "$cert_path")")
}

build_san_list() {
  local raw="${1//,/ }"
  local dns_names=("localhost" "core" "proxy" "web")
  local ip_addrs=("127.0.0.1" "::1")
  local token

  for token in $raw; do
    [[ -z "$token" ]] && continue
    if [[ "$token" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || [[ "$token" == *:* ]]; then
      ip_addrs+=("$token")
    else
      if ! [[ "$token" =~ ^[A-Za-z0-9*._-]+$ ]]; then
        echo "error: invalid SAN hostname or IP '${token}'" >&2
        exit 2
      fi
      dns_names+=("$token")
    fi
  done

  local san=""
  local seen=" "
  for token in "${dns_names[@]}"; do
    if [[ "$seen" != *" DNS:${token} "* ]]; then
      seen+="DNS:${token} "
      san+="${san:+,}DNS:${token}"
    fi
  done
  for token in "${ip_addrs[@]}"; do
    if [[ "$seen" != *" IP:${token} "* ]]; then
      seen+="IP:${token} "
      san+="${san:+,}IP:${token}"
    fi
  done
  printf '%s' "$san"
}

generate_server_cert() {
  local key_path="${secrets_dir}/server.key"
  local cert_path="${secrets_dir}/server.crt"
  local ca_key="${secrets_dir}/tls-ca.key"
  local ca_cert="${secrets_dir}/tls-ca.crt"

  require_pair_consistent "server TLS" "$key_path" "$cert_path"
  if [[ -e "$key_path" ]]; then
    check_nonempty "$key_path"
    check_nonempty "$cert_path"
    kept+=("server.key" "server.crt")
    return 0
  fi

  if [[ ! -s "$ca_key" || ! -s "$ca_cert" ]]; then
    echo "error: missing tls-ca.key or tls-ca.crt in ${secrets_dir} to sign server.crt" >&2
    exit 1
  fi

  local san
  san="$(build_san_list "$tls_names")"

  cat > "${tmp_dir}/server.cnf" <<EOF
[req]
distinguished_name = dn
req_extensions = v3_req
prompt = no

[dn]
CN = localhost

[v3_req]
subjectAltName = ${san}
basicConstraints = critical, CA:false
keyUsage = critical, digitalSignature, keyEncipherment
extendedKeyUsage = serverAuth
EOF

  openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "${tmp_dir}/server.key" 2>/dev/null
  chmod 600 "${tmp_dir}/server.key"
  openssl req -new -sha256 -key "${tmp_dir}/server.key" -config "${tmp_dir}/server.cnf" -out "${tmp_dir}/server.csr"
  openssl x509 -req -sha256 -days "$days" \
    -in "${tmp_dir}/server.csr" \
    -CA "$ca_cert" -CAkey "$ca_key" -CAcreateserial \
    -CAserial "${tmp_dir}/tls-ca.srl" \
    -extfile "${tmp_dir}/server.cnf" -extensions v3_req \
    -out "${tmp_dir}/server.crt" 2>/dev/null
  chmod 644 "${tmp_dir}/server.crt"

  mv -n "${tmp_dir}/server.key" "$key_path"
  mv -n "${tmp_dir}/server.crt" "$cert_path"
  created+=("server.key" "server.crt")
}

generate_secret_file "db-password" "${secrets_dir}/db-password" 24
generate_secret_file "setup-token" "${secrets_dir}/setup-token" 24
generate_ca "agent-ca" "InfraVey Agent CA" "${secrets_dir}/agent-ca.key" "${secrets_dir}/agent-ca.crt"
generate_ca "tls-ca" "InfraVey Local TLS CA" "${secrets_dir}/tls-ca.key" "${secrets_dir}/tls-ca.crt"
generate_server_cert

# Ensure containers running as non-root (postgres/core/caddy) can read mounted secret files
# while the directory itself remains 0700 owned by the host user.
chmod 644 "${secrets_dir}/db-password" "${secrets_dir}/setup-token" "${secrets_dir}/agent-ca.key" "${secrets_dir}/agent-ca.crt" "${secrets_dir}/tls-ca.crt" "${secrets_dir}/server.key" "${secrets_dir}/server.crt" 2>/dev/null || true
chmod 600 "${secrets_dir}/tls-ca.key"

echo "InfraVey secrets directory: ${secrets_dir}"
if [[ ${#created[@]} -gt 0 ]]; then
  echo "Created: ${created[*]}"
fi
if [[ ${#kept[@]} -gt 0 ]]; then
  echo "Kept existing (not overwritten): ${kept[*]}"
fi
if [[ -n "$tls_names" && " ${kept[*]} " == *" server.crt "* ]]; then
  echo "note: server.crt already existed so --tls-names was not applied; remove server.key server.crt and re-run to regenerate with new SANs" >&2
fi
echo "Trust root for browser/agent TLS: ${secrets_dir}/tls-ca.crt"
echo "Initial setup token file:        ${secrets_dir}/setup-token"
