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
  if [[ -s cert/ca.crt ]] && curl --noproxy '*' --max-time 3 --cacert cert/ca.crt -fsS https://127.0.0.1:8443/healthz >/dev/null 2>&1; then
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
panel_port=8443
save_login() {
  local file
  file=$(mktemp "$root/.login.XXXXXXXX")
  sed -n 's/^ADMIN_API_TOKEN=//p' master.env >"$file"
  [[ -s $file ]] || { rm -f "$file"; echo 'Missing ADMIN_API_TOKEN in master.env' >&2; return 1; }
  mv -fT "$file" "$root/login"
}
show_panel() {
  local address url="https://127.0.0.1:$panel_port"
  address=$(ip -4 -o addr show scope global | awk 'NR==1{split($4,a,"/"); print a[1]}')
  echo "Checking panel TLS on port $panel_port"
  curl --noproxy '*' --retry 10 --retry-connrefused --retry-delay 1 --max-time 5 --cacert cert/ca.crt -fsS "$url/healthz" || {
    echo "Check the listener on $panel_port and journalctl -u vpnsopr-master" >&2
    ss -ltnp "sport = :$panel_port" >&2 || true
    return 1
  }
  curl --noproxy '*' --cacert cert/ca.crt --max-time 5 -fsS "$url/" -o /dev/null
  echo
  echo 'Checking agent TLS on port 9443'
  sed -n 's/^VPNSOPR_AGENT_TOKEN=/Authorization: Bearer /p' /etc/vpnsopr-agent.env | curl --noproxy '*' --retry 5 --retry-connrefused --retry-delay 1 -H @- --cert cert/master.crt --key cert/master.key --cacert cert/ca.crt --max-time 10 -fsS https://127.0.0.1:9443/v1/metrics -o /dev/null
  echo "https://${address:-127.0.0.1}:$panel_port/"
  openssl x509 -in cert/panel.crt -noout -fingerprint -sha256
  echo 'Admin token: sudo cat /opt/vpnsopr/login'
  echo "Ready in ${SECONDS}s"
}

# A checkout alone is not evidence of a working Docker deployment.
legacy=0
if [[ -f master.env ]] && grep -qxF 'DATABASE_URL=sqlite:////data/panel.db' master.env; then
  legacy=1
fi
if [[ -d src || $legacy == 1 ]]; then
  if command -v docker >/dev/null; then
    containers=$(docker container ls -a --format '{{.Names}}') || {
      echo 'Cannot verify the Docker state. Check systemctl status docker and retry.'
      exit 1
    }
    if grep -qxF vpnsopr-master <<<"$containers"; then
      [[ $legacy == 1 && -f /etc/vpnsopr-agent.env ]] || { echo 'Unexpected container or missing configuration. Check docker logs vpnsopr-master'; exit 1; }
      echo 'Reusing existing Docker panel and data.'
      systemctl start vpnsopr-agent
      if [[ $(docker inspect -f '{{.State.Status}}' vpnsopr-master) != running ]]; then
        docker start vpnsopr-master
      fi
      save_login
      show_panel
      exit 0
    fi
  elif [[ -d /var/lib/docker/containers && $legacy == 1 ]]; then
    echo 'Docker state cannot be verified. Restore Docker CLI and retry.'
    exit 1
  fi
  echo 'No existing Master container. Continuing the fast installation.'
fi
if [[ -f master.env && $legacy == 0 ]] && ! grep -qxF 'DATABASE_URL=sqlite:////opt/vpnsopr/data/panel.db' master.env; then
  echo 'Unrecognized database configuration. Existing files left in place.'
  exit 1
fi
if [[ -f data/panel.db && ! -f /etc/vpnsopr-agent.env ]]; then
  echo 'Restore /etc/vpnsopr-agent.env before reusing the existing database.'
  exit 1
fi
if [[ ! -f master.env && -e /etc/vpnsopr-agent.env ]]; then
  echo "Existing agent detected"; exit 1
fi
tmp=$(mktemp -d "$root/.setup.XXXXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
repo=mhsnzar309-netizen/VPNSOPR-PANEL
download() {
  local host=${1#https://}
  echo "Downloading $2 from ${host%%/*} ..." >&2
  curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 20 --max-time "$3" "$1" -o "$2"
}
# ZIPs from fast.yml run 49863414583. Update the commit and both hashes together.
prepare_bundle() {
  local digest ref=dcd05d759839ccb1fc99b68b18932c5c89b2cf74
  cd "$tmp"
  case "$arch" in
    amd64) digest=sha256:c8ca2b44677b7a0ad4ec276b0009b4f999526f77b580a53c1e0f39bc0613ada2 ;;
    arm64) digest=sha256:d7714118201abdeb414f6bdee5291b7ba978d9f7903e9259deb849b2e9faf047 ;;
    *) return 1 ;;
  esac
  if [[ -n ${VPNSOPR_BUNDLE:-} ]]; then
    [[ $VPNSOPR_BUNDLE == /* && -f $VPNSOPR_BUNDLE ]] || { echo 'Expected absolute ZIP file path.' >&2; return 1; }
    cp -- "$VPNSOPR_BUNDLE" app.zip
  else
    download "https://raw.githubusercontent.com/$repo/$ref/linux-$arch.zip" app.zip 300 ||
      download "https://github.com/$repo/raw/$ref/linux-$arch.zip" app.zip 300 || {
        echo "Download failed. See README for local linux-$arch.zip installation." >&2
        return 1
      }
  fi
  echo "${digest#sha256:}  app.zip" | sha256sum -c - || { echo 'Invalid ZIP checksum. Installation stopped.' >&2; return 1; }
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
chmod 755 "$root"
if (( legacy )); then
  backup=$(mktemp -d "$root/backup.XXXXXXXX")
  cp -p master.env "$backup/"
  if [[ -f data/panel.db ]]; then
    python3 - "$backup/panel.db" <<'PYBACKUP'
import sqlite3,sys
with sqlite3.connect("file:data/panel.db?mode=ro",uri=True) as old, sqlite3.connect(sys.argv[1]) as new:
    old.backup(new)
PYBACKUP
  fi
  echo "Saved previous configuration and available database in $backup"
  sed -e 's|^DATABASE_URL=sqlite:////data/panel.db$|DATABASE_URL=sqlite:////opt/vpnsopr/data/panel.db|' \
      -e '/^MASTER_.*_FILE=/s|=/cert/|=/opt/vpnsopr/cert/|' master.env >"$tmp/native.env"
  mv "$tmp/native.env" master.env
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
save_login
address=$(ip -4 -o addr show scope global | awk 'NR==1{split($4,a,"/"); print a[1]}')
address=${address:-127.0.0.1}
cd pki
if [[ ! -s ca.crt ]]; then
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 3650 -subj /CN=VPNSOPR-CA -keyout ca.key -out ca.crt
fi
repair_cert() {
  local name=$1
  # Only renew locally issued server leaves, keeping the key and CA.
  [[ $(openssl x509 -in "$name.crt" -noout -subject -nameopt RFC2253) == "subject=CN=$name" &&
     $(openssl x509 -in ca.crt -noout -subject -nameopt RFC2253) == "subject=CN=VPNSOPR-CA" &&
     -s $name.key && -s ca.key ]] &&
    openssl verify -no_check_time -CAfile ca.crt "$name.crt" >/dev/null || {
      echo "Cannot renew unmanaged $name.crt. Check its issuer and IP SAN." >&2
      return 1
    }
  local backup
  backup=$(mktemp -d "$root/backup.XXXXXXXX")
  cp -p "$name.crt" "$backup/"
  echo "Saved $name.crt in $backup before local TLS repair"
}
for name in master agent panel; do
  if [[ -s $name.crt ]]; then
    [[ $name != master ]] || continue
    if openssl verify -CAfile ca.crt -purpose sslserver -verify_ip 127.0.0.1 "$name.crt" >/dev/null 2>&1; then
      continue
    fi
    repair_cert "$name"
  fi
  usage=serverAuth
  [[ $name != master ]] || usage=clientAuth
  if [[ ! -s $name.key ]]; then
    openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "$name.key"
  fi
  openssl req -new -key "$name.key" -subj "/CN=$name" -out "$tmp/$name.csr"
  printf '[leaf]\nextendedKeyUsage=%s\nsubjectAltName=IP:127.0.0.1,IP:%s\n' "$usage" "$address" >"$tmp/extensions"
  openssl x509 -req -in "$tmp/$name.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 825 -extfile "$tmp/extensions" -extensions leaf -out "$tmp/$name.crt"
  if [[ $name != master ]]; then
    openssl verify -CAfile ca.crt -purpose sslserver -verify_ip 127.0.0.1 "$tmp/$name.crt"
  fi
  mv "$tmp/$name.crt" "$name.crt"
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
for file in data data/panel.db{,-wal,-shm,-journal}; do
  if [[ -e $file ]]; then chown -h vpnsopr-master:vpnsopr-master "$file"; fi
done
chgrp vpnsopr-master cert cert/*
chmod 750 cert
chmod 640 cert/*
bash runtime/install.sh "$root/runtime/vpnsopr-agent" </dev/null
systemctl restart vpnsopr-agent
(
  cd runtime
  set -a
  while IFS= read -r setting; do
    case "$setting" in
      ADMIN_API_TOKEN=*|NODE_TOKEN_ENCRYPTION_KEY=*|DATABASE_URL=*|MASTER_*_FILE=*|AGENT_REQUEST_TIMEOUT_SECONDS=*) export "$setting" ;;
    esac
  done < ../master.env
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
unit=/etc/systemd/system/vpnsopr-master.service
if [[ -f $unit ]]; then
  saved=$(sed -n 's|^ExecStart=/opt/vpnsopr/runtime/python/bin/python3 .* --port \([0-9]*\) .*|\1|p' "$unit")
  panel_port=${saved:-8443}
fi
panel_port=${VPNSOPR_PORT:-$panel_port}
[[ $panel_port =~ ^[1-9][0-9]{3,4}$ ]] && (( panel_port >= 1024 && panel_port <= 65535 && panel_port != 9443 )) ||
  { echo 'Invalid VPNSOPR_PORT'; exit 1; }
cat >"$tmp/master.service" <<'UNIT'
[Unit]
Description=VPNSOPR Master
After=network-online.target vpnsopr-agent.service
[Service]
User=vpnsopr-master
WorkingDirectory=/opt/vpnsopr/runtime
EnvironmentFile=/opt/vpnsopr/master.env
Environment=PYTHONPATH=/opt/vpnsopr/runtime/lib
Environment=PYTHONDONTWRITEBYTECODE=1
ExecStart=/opt/vpnsopr/runtime/python/bin/python3 -m uvicorn app.main:app --host 0.0.0.0 --port @PORT@ --ssl-keyfile /opt/vpnsopr/cert/panel.key --ssl-certfile /opt/vpnsopr/cert/panel.crt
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
sed "s/@PORT@/$panel_port/" "$tmp/master.service" >"$unit"
chmod 644 "$unit"
systemctl daemon-reload
systemctl enable vpnsopr-master
systemctl restart vpnsopr-master
show_panel
} 9>&-
