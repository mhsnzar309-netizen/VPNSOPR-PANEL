#!/usr/bin/env sh
set -eu

# Installs an already-built binary and a root-owned environment file.
# Certificates and the per-node token must be provisioned before running this script.
if [ "$(id -u)" -ne 0 ]; then
  echo "Run this installer as root." >&2
  exit 1
fi
SOURCE_BIN=${1:-"$(dirname "$0")/dist/vpnsopr-agent"}
ENV_FILE=${2:-/etc/vpnsopr-agent.env}
if [ ! -x "$SOURCE_BIN" ]; then
  echo "Agent binary not found or not executable: $SOURCE_BIN" >&2
  exit 1
fi
if [ ! -f "$ENV_FILE" ]; then
  echo "Create $ENV_FILE with TLS paths and VPNSOPR_AGENT_TOKEN first." >&2
  exit 1
fi
chmod 0600 "$ENV_FILE"
install -d -m 0750 /usr/local/lib/vpnsopr /etc/systemd/system
install -m 0750 "$SOURCE_BIN" /usr/local/lib/vpnsopr/vpnsopr-agent
cat >/etc/systemd/system/vpnsopr-agent.service <<'UNIT'
[Unit]
Description=VPNSOPR Kernel Tunnel Node Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=root
Group=root
EnvironmentFile=/etc/vpnsopr-agent.env
Environment=PATH=/usr/sbin:/usr/bin:/sbin:/bin
ExecStart=/usr/local/lib/vpnsopr/vpnsopr-agent
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
CapabilityBoundingSet=CAP_NET_ADMIN
AmbientCapabilities=CAP_NET_ADMIN
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
LockPersonality=true
MemoryDenyWriteExecute=true

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable --now vpnsopr-agent.service
systemctl --no-pager --full status vpnsopr-agent.service
