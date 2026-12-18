#!/usr/bin/env bash
# Installs, enrolls and starts the InfraVey agent as a systemd service.
# Run as root on the Linux host to be monitored. Review before running.
set -euo pipefail

usage() {
  cat <<'EOF'
Usage:
  install.sh --binary FILE --address HOST:PORT [--ca FILE] [--server https://HOST[:PORT] --token-file FILE]
  install.sh --uninstall [--purge]

Install:
  --binary FILE      infravey-agent binary built for this host's architecture
  --address H:P      Core gRPC address the agent reports to (e.g. infravey.example.net:9443)
  --ca FILE          CA that signed the Core server certificate (omit for a public CA)
  --server URL       Core HTTPS origin, required to enroll (e.g. https://infravey.example.net:8443)
  --token-file FILE  one-time enrollment token; required when the host is not enrolled yet

  Re-running updates the binary, unit, CA and settings. An existing identity is
  kept, so --token-file is only needed the first time.

Uninstall:
  --uninstall        stop and remove the service, binary and /etc/infravey-agent
  --purge            also delete the identity and the infravey-agent user
                     (revoke the agent in the web UI first)
EOF
}

readonly AGENT_USER=infravey-agent
readonly BIN=/usr/local/bin/infravey-agent
readonly ETC=/etc/infravey-agent
readonly STATE=/var/lib/infravey-agent
readonly UNIT=/etc/systemd/system/infravey-agent.service
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

die() { echo "error: $*" >&2; exit 1; }

binary="" address="" ca="" server="" token_file="" uninstall=0 purge=0
while [[ $# -gt 0 ]]; do
  case "$1" in
    --binary|--address|--ca|--server|--token-file)
      [[ $# -ge 2 && -n "$2" ]] || die "$1 requires a value"
      case "$1" in
        --binary) binary="$2" ;;
        --address) address="$2" ;;
        --ca) ca="$2" ;;
        --server) server="$2" ;;
        --token-file) token_file="$2" ;;
      esac
      shift 2 ;;
    --uninstall) uninstall=1; shift ;;
    --purge) purge=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; die "unknown argument '$1'" ;;
  esac
done

[[ $EUID -eq 0 ]] || die "run as root (for example with sudo)"
[[ -d /run/systemd/system ]] || die "systemd is not running on this host"

if [[ $uninstall -eq 1 ]]; then
  systemctl disable --now infravey-agent.service 2>/dev/null || true
  rm -f "$UNIT" "$BIN"
  rm -rf "$ETC"
  systemctl daemon-reload
  if [[ $purge -eq 1 ]]; then
    rm -rf "$STATE"
    if getent passwd "$AGENT_USER" >/dev/null; then userdel "$AGENT_USER"; fi
    echo "Removed the agent, its identity and the $AGENT_USER user."
  else
    echo "Removed the agent service. Identity kept in $STATE (use --purge to delete it)."
  fi
  exit 0
fi
[[ $purge -eq 0 ]] || die "--purge is only valid with --uninstall"

# Validate inputs before changing anything on the host.
[[ -n "$binary" && -f "$binary" ]] || die "--binary must name the agent binary"
[[ -n "$address" ]] || die "--address is required"
[[ "$address" =~ ^(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9.-]+):[0-9]{1,5}$ ]] || die "--address must be HOST:PORT"
if [[ -n "$server" ]]; then
  [[ "$server" =~ ^https://(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9.-]+)(:[0-9]{1,5})?/?$ ]] || die "--server must be an https:// origin"
fi
if [[ -n "$ca" ]]; then
  [[ -f "$ca" ]] || die "--ca file not found"
  grep -q -- '-----BEGIN CERTIFICATE-----' "$ca" || die "--ca must be a PEM certificate"
  ! grep -q -- 'PRIVATE KEY' "$ca" || die "--ca contains a private key; copy only the CA certificate"
fi
[[ -f "$script_dir/infravey-agent.service" ]] || die "infravey-agent.service must be next to this script"
"$binary" --help >/dev/null 2>&1 || die "--binary does not run on this host (wrong architecture?)"

enrolled=0
[[ -f "$STATE/identity.json" ]] && enrolled=1
if [[ $enrolled -eq 0 ]]; then
  [[ -n "$token_file" && -f "$token_file" ]] || die "this host is not enrolled yet; pass --token-file"
  [[ -n "$server" ]] || die "this host is not enrolled yet; pass --server"
elif [[ -n "$token_file" ]]; then
  echo "Already enrolled; ignoring --token-file (the token stays unused)."
fi

if ! getent passwd "$AGENT_USER" >/dev/null; then
  useradd --system --user-group --home-dir /nonexistent --no-create-home \
    --shell /usr/sbin/nologin --comment "InfraVey agent" "$AGENT_USER"
fi

install -m 0755 -o root -g root "$binary" "$BIN"
install -d -m 0755 -o root -g root "$ETC"
ca_line=""
if [[ -n "$ca" ]]; then
  install -m 0644 -o root -g root "$ca" "$ETC/server-ca.crt"
  ca_line="INFRAVEY_AGENT_CA=$ETC/server-ca.crt"
else
  rm -f "$ETC/server-ca.crt"
fi
env_tmp="$(mktemp "$ETC/.agent.env.XXXXXX")"
{
  echo "# Managed by install.sh"
  echo "INFRAVEY_AGENT_ADDRESS=$address"
  echo "INFRAVEY_AGENT_STATE_DIR=$STATE"
  [[ -n "$server" ]] && echo "INFRAVEY_AGENT_SERVER=${server%/}"
  [[ -n "$ca_line" ]] && echo "$ca_line"
} >"$env_tmp"
chown root:"$AGENT_USER" "$env_tmp"
chmod 0640 "$env_tmp"
mv -f "$env_tmp" "$ETC/agent.env"

install -d -m 0700 -o "$AGENT_USER" -g "$AGENT_USER" "$STATE"
install -m 0644 -o root -g root "$script_dir/infravey-agent.service" "$UNIT"

if [[ $enrolled -eq 0 ]]; then
  # The agent only accepts a token file it owns with mode 0600.
  token_dir="$(mktemp -d)"
  trap 'rm -rf "$token_dir"' EXIT
  chown "$AGENT_USER":"$AGENT_USER" "$token_dir"
  chmod 0700 "$token_dir"
  install -m 0600 -o "$AGENT_USER" -g "$AGENT_USER" "$token_file" "$token_dir/token"
  enroll_args=(enroll --server "${server%/}" --state-dir "$STATE" --token-file "$token_dir/token")
  [[ -n "$ca" ]] && enroll_args+=(--ca "$ETC/server-ca.crt")
  runuser -u "$AGENT_USER" -- "$BIN" "${enroll_args[@]}"
  rm -rf "$token_dir"
  trap - EXIT
  echo "Enrolled. You can delete $token_file; it cannot be used again."
fi

systemctl daemon-reload
systemctl enable infravey-agent.service >/dev/null
systemctl restart infravey-agent.service
sleep 2
if systemctl is-active --quiet infravey-agent.service; then
  echo "infravey-agent is running. Logs: journalctl -u infravey-agent -f"
else
  systemctl --no-pager --lines=20 status infravey-agent.service || true
  die "infravey-agent failed to start"
fi
