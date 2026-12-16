#!/bin/bash
set -Eeuo pipefail
SECONDS=0
umask 077
[[ $EUID == 0 ]] || { echo 'Run with sudo bash'; exit 1; }
source /etc/os-release
[[ $ID == ubuntu && ( $VERSION_ID == 22.04 || $VERSION_ID == 24.04 || $VERSION_ID == 26.04 ) ]] || { echo 'Requires Ubuntu 22.04, 24.04 or 26.04'; exit 1; }
root=/opt/vpnsopr
export DEBIAN_FRONTEND=noninteractive

arch=$(dpkg --print-architecture)
case "$arch" in
  amd64|arm64) ;;
  *) echo "Requires amd64 or arm64"; exit 1 ;;
esac
if [[ -d $root/src ]]; then
  echo 'Existing Docker installation. Use install-source.sh to manage it.'
  exit 1
fi
install -d -m 755 "$root"
cd "$root"
exec 9>install.lock
flock -n 9 || exit 1
if [[ ! -f master.env && -e /etc/vpnsopr-agent.env ]]; then
  echo "Existing agent detected"; exit 1
fi
tmp=$(mktemp -d "$root/.setup.XXXXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
repo=mhsnzar309-netizen/VPNSOPR-PANEL
download() {
  curl -fsSL --proto '=https' --proto-redir '=https' --retry 1 --connect-timeout 6 --max-time 90 "$1" -o "$2"
}
prepare_bundle() {
  cd "$tmp"
  download "https://api.github.com/repos/$repo/actions/workflows/fast.yml/runs?branch=main&status=success&event=push&per_page=1" run.json
  run=$(python3 -c 'import json; print(int(json.load(open("run.json"))["workflow_runs"][0]["id"]))')
  download "https://api.github.com/repos/$repo/actions/runs/$run/artifacts" info.json
  read -r id digest < <(python3 - "$arch" <<'PY'
import json,sys
for entry in json.load(open("info.json"))["artifacts"]:
    if entry["name"]=="linux-"+sys.argv[1] and not entry["expired"]:
        print(int(entry["id"]),entry["digest"])
        break
PY
  )
  [[ $digest =~ ^sha256:[a-f0-9]{64}$ ]]
  download "https://nightly.link/$repo/actions/artifacts/$id.zip" app.zip
  echo "${digest#sha256:}  app.zip" | sha256sum -c -
  mkdir extracted
  python3 -m zipfile -e app.zip .
  tar --no-same-owner -xzf "vpnsopr-$arch.tgz" -C extracted
  chmod -R a+rX extracted
  test -x extracted/python/bin/python3
  test -x extracted/vpnsopr-agent
  mv extracted "$root/runtime"
}
need=()
for spec in ip:iproute2 ping:iputils-ping wg:wireguard-tools openssl:openssl python3:python3 runuser:util-linux; do
  command -v "${spec%:*}" >/dev/null || need+=("${spec#*:}")
done
packages() {
  if ! apt-get install -y --no-install-recommends "${need[@]}"; then
    apt-get update -qq
    apt-get install -y --no-install-recommends "${need[@]}"
  fi
}
if ! command -v python3 >/dev/null; then packages; need=(); fi
if [[ ! -d runtime ]]; then
  prepare_bundle </dev/null &
  job=$!
  if (( ${#need[@]} )); then packages </dev/null; fi
  wait "$job" || { echo 'Fast bundle unavailable. See install-source.sh in the README.'; exit 1; }
elif (( ${#need[@]} )); then
  packages </dev/null
fi
install -d -m 700 data pki
if [[ ! -f master.env ]]; then
  [[ ! -e data/panel.db && ! -e /etc/vpnsopr-agent.env ]] || { echo 'Existing deployment detected'; exit 1; }
  {
    echo "ADMIN_API_TOKEN=$(openssl rand -hex 32)"
    echo "NODE_TOKEN_ENCRYPTION_KEY=$(openssl rand -base64 32 | tr '+/' '-_')"
    echo DATABASE_URL=sqlite:////opt/vpnsopr/data/panel.db
    echo MASTER_AGENT_CA_FILE=/opt/vpnsopr/cert/ca.crt
    echo MASTER_CLIENT_CERT_FILE=/opt/vpnsopr/cert/master.crt
    echo MASTER_CLIENT_KEY_FILE=/opt/vpnsopr/cert/master.key
    echo AGENT_REQUEST_TIMEOUT_SECONDS=30
  } >master.env.tmp
  mv master.env.tmp master.env
fi
address=$(ip -4 -o addr show scope global | awk 'NR==1{split($4,a,"/"); print a[1]}')
address=${address:-127.0.0.1}
cd pki
if [[ ! -s ca.crt ]]; then
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 3650 -subj /CN=VPNSOPR-CA -keyout ca.key -out ca.crt
fi
for name in master agent panel; do
  [[ -s $name.crt ]] && continue
  usage=serverAuth
  [[ $name != master ]] || usage=clientAuth
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$name" -keyout "$name.key" -out "$name.csr"
  printf 'extendedKeyUsage=%s\nsubjectAltName=IP:127.0.0.1,IP:%s\n' "$usage" "$address" >extensions
  openssl x509 -req -in "$name.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 825 -extfile extensions -out "$name.crt"
done
cd "$root"
install -d -m 700 cert
cp pki/{ca.crt,panel.crt,panel.key,master.crt,master.key} cert/
if [[ ! -f /etc/vpnsopr-agent.env ]]; then
  {
    echo VPNSOPR_LISTEN_ADDR=127.0.0.1:9443
    echo "VPNSOPR_AGENT_TOKEN=$(openssl rand -hex 32)"
    echo VPNSOPR_TLS_CERT=$root/pki/agent.crt
    echo VPNSOPR_TLS_KEY=$root/pki/agent.key
    echo VPNSOPR_MASTER_CLIENT_CA=$root/pki/ca.crt
    echo GOMEMLIMIT=64MiB
  } >/etc/vpnsopr-agent.env
fi

if ! id vpnsopr-master >/dev/null 2>&1; then
  useradd --system --user-group --no-create-home --home-dir "$root/data" --shell /usr/sbin/nologin vpnsopr-master
fi
chown vpnsopr-master:vpnsopr-master data
chgrp vpnsopr-master cert cert/*
chmod 750 cert
chmod 640 cert/*
bash runtime/install.sh "$root/runtime/vpnsopr-agent" </dev/null
(
  cd runtime
  set -a
  source ../master.env
  VPNSOPR_AGENT_TOKEN=$(sed -n "s/^VPNSOPR_AGENT_TOKEN=//p" /etc/vpnsopr-agent.env)
  set +a
  runuser -u vpnsopr-master -- env PYTHONPATH="$root/runtime/lib" PYTHONDONTWRITEBYTECODE=1 python/bin/python3 - <<'PY'
import os
from alembic.config import Config
from alembic.command import upgrade
from app.database import SessionLocal
from app.models import Node
from app.security import _fernet
upgrade(Config('alembic.ini'), 'head')
with SessionLocal() as db:
    if not db.query(Node).filter_by(name='local').first():
        db.add(Node(name='local',agent_url='https://127.0.0.1:9443',agent_token_ciphertext=_fernet().encrypt(os.environ['VPNSOPR_AGENT_TOKEN'].encode()).decode()))
        db.commit()
PY
)
cat >/etc/systemd/system/vpnsopr-master.service <<'UNIT'
[Unit]
Description=VPNSOPR Master
After=network-online.target vpnsopr-agent.service
[Service]
User=vpnsopr-master
WorkingDirectory=/opt/vpnsopr/runtime
EnvironmentFile=/opt/vpnsopr/master.env
Environment=PYTHONPATH=/opt/vpnsopr/runtime/lib
Environment=PYTHONDONTWRITEBYTECODE=1
ExecStart=/opt/vpnsopr/runtime/python/bin/python3 -m uvicorn app.main:app --host 0.0.0.0 --port 8443 --ssl-keyfile /opt/vpnsopr/cert/panel.key --ssl-certfile /opt/vpnsopr/cert/panel.crt
Restart=on-failure
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=/opt/vpnsopr/data
MemoryMax=384M
UMask=0077
[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable --now vpnsopr-master
curl --retry 10 --retry-connrefused --retry-delay 1 --cacert cert/ca.crt -fsS https://127.0.0.1:8443/healthz
curl --cacert cert/ca.crt -fsS https://127.0.0.1:8443/ -o /dev/null
sed -n 's/^VPNSOPR_AGENT_TOKEN=/Authorization: Bearer /p' /etc/vpnsopr-agent.env | curl -H @- --cert cert/master.crt --key cert/master.key --cacert cert/ca.crt -fsS https://127.0.0.1:9443/v1/metrics -o /dev/null
echo
echo "https://$address:8443/"
openssl x509 -in cert/panel.crt -noout -fingerprint -sha256
echo 'Admin token: sudo cat /opt/vpnsopr/login'
sed -n 's/^ADMIN_API_TOKEN=//p' master.env >login
if [[ -t 1 ]]; then cat login; fi
echo "Ready in ${SECONDS}s"
