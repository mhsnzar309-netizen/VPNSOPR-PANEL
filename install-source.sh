#!/bin/bash
set -Eeuo pipefail
umask 077
[[ $EUID == 0 ]] || { echo 'Run with sudo bash'; exit 1; }
source /etc/os-release
[[ $ID == ubuntu && ( $VERSION_ID == 22.04 || $VERSION_ID == 24.04 || $VERSION_ID == 26.04 ) ]] || { echo 'Requires Ubuntu 22.04, 24.04 or 26.04'; exit 1; }
root=/opt/vpnsopr
export DEBIAN_FRONTEND=noninteractive
mkdir -p "$root"
cd "$root"
command -v flock >/dev/null || { echo 'Missing flock. Install util-linux.' >&2; exit 1; }
exec 9>>install.lock
report_installers() {
  local fd pid
  echo 'Processes with install.lock open (PID, parent, elapsed, state, name):' >&2
  for fd in /proc/[0-9]*/fd/*; do
    [[ "$fd" -ef "$root/install.lock" ]] || continue
    pid=${fd#/proc/}
    pid=${pid%%/*}
    [[ "$pid" != "$$" ]] || continue
    ps -p "$pid" -o pid=,ppid=,etime=,stat=,comm= >&2 || true
  done
}
if flock -n -E 75 9; then
  :
else
  rc=$?
  [[ $rc == 75 ]] || { echo "flock failed ($rc)" >&2; exit "$rc"; }
  if [[ -s cert/ca.crt ]] && curl --max-time 3 --cacert cert/ca.crt -fsS https://127.0.0.1:8443/healthz >/dev/null 2>&1; then
    echo 'Existing panel API is responding on HTTPS port 8443. Installer lock is busy. No changes made.'
    [[ ! -s login ]] || echo 'Admin token: sudo cat /opt/vpnsopr/login'
    exit 0
  fi
  report_installers
  echo 'Waiting up to 45 seconds for the existing installer lock...' >&2
  flock -w 45 -E 75 9 || {
    rc=$?
    if [[ $rc == 75 ]]; then
      echo 'Lock still busy. Do not remove install.lock.' >&2
      report_installers
    else
      echo "flock failed ($rc)" >&2
    fi
    exit "$rc"
  }
fi
# Bash saves the open lock descriptor for the group and closes it on exec.
{
apt-get update -qq
apt-get install -y ca-certificates git openssl curl iproute2 wireguard-tools iputils-ping
if ! command -v docker >/dev/null; then
  packages=(docker.io)
  if [[ $VERSION_ID == 26.04 ]]; then
    packages+=(docker-cli docker-buildx)
  fi
  apt-get install -y "${packages[@]}"
fi
if [[ $VERSION_ID == 26.04 ]] && ! docker buildx version >/dev/null 2>&1; then
  if dpkg-query -W -f='${Status}' docker-ce-cli 2>/dev/null | grep -q 'install ok installed'; then
    apt-get install -y docker-buildx-plugin
  else
    apt-get install -y docker-buildx
  fi
fi
systemctl enable --now docker
if [[ ! -d src ]]; then
  git clone --depth=1 https://github.com/mhsnzar309-netizen/VPNSOPR-PANEL.git src
fi
install -d -m 700 data pki
if [[ ! -f master.env ]]; then
  [[ ! -e data/panel.db && ! -e /etc/vpnsopr-agent.env ]] || { echo 'Existing deployment detected'; exit 1; }
  {
    echo "ADMIN_API_TOKEN=$(openssl rand -hex 32)"
    echo "NODE_TOKEN_ENCRYPTION_KEY=$(openssl rand -base64 32 | tr '+/' '-_')"
    echo DATABASE_URL=sqlite:////data/panel.db
    echo MASTER_AGENT_CA_FILE=/cert/ca.crt
    echo MASTER_CLIENT_CERT_FILE=/cert/master.crt
    echo MASTER_CLIENT_KEY_FILE=/cert/master.key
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
if ! docker image inspect vpnsopr:local >/dev/null 2>&1; then
  if docker buildx version >/dev/null 2>&1; then
    DOCKER_BUILDKIT=1 docker build --secret id=ca,src=/etc/ssl/certs/ca-certificates.crt -t vpnsopr:local -f src/backend/Dockerfile src
  else
    sed 's|--mount=type=secret,id=ca ||g' src/backend/Dockerfile | DOCKER_BUILDKIT=0 docker build -t vpnsopr:local -f - src
  fi
fi
if [[ ! -x src/agent/dist/vpnsopr-agent ]]; then
  docker run --rm --network none -e GOARCH="$(dpkg --print-architecture)" -e GOMAXPROCS=1 -e GOMEMLIMIT=350MiB -v "$root/src/agent:/src" -w /src golang:1.25-alpine sh build.sh
fi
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
bash src/agent/install.sh
systemctl restart vpnsopr-agent
opts=(--network host --env-file "$root/master.env" -v "$root/data:/data" -v "$root/cert:/cert:ro" --cap-drop ALL --security-opt no-new-privileges --memory 384m)
if ! docker container inspect vpnsopr-master >/dev/null 2>&1; then
  docker run --rm -i "${opts[@]}" --env-file /etc/vpnsopr-agent.env vpnsopr:local python - <<'PY'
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
  docker run -d --name vpnsopr-master --restart unless-stopped "${opts[@]}" vpnsopr:local uvicorn app.main:app --host 0.0.0.0 --port 8443 --ssl-keyfile /cert/panel.key --ssl-certfile /cert/panel.crt
else
  docker start vpnsopr-master
fi
curl --retry 10 --retry-connrefused --retry-delay 2 --cacert cert/ca.crt -fsS https://127.0.0.1:8443/healthz
curl --cacert cert/ca.crt -fsS https://127.0.0.1:8443/ -o /dev/null
sed -n 's/^VPNSOPR_AGENT_TOKEN=/Authorization: Bearer /p' /etc/vpnsopr-agent.env | curl -H @- --cert cert/master.crt --key cert/master.key --cacert cert/ca.crt -fsS https://127.0.0.1:9443/v1/metrics -o /dev/null
echo
echo "https://$address:8443/"
openssl x509 -in cert/panel.crt -noout -fingerprint -sha256
echo 'Admin token: sudo cat /opt/vpnsopr/login'
sed -n 's/^ADMIN_API_TOKEN=//p' master.env >login
if [[ -t 1 ]]; then cat login; fi
} 9>&-
