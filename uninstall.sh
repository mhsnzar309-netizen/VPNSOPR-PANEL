#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

fail() { echo "$*" >&2; exit 1; }

main() {
  local root=/opt/vpnsopr units=/etc/systemd/system agent=/etc/vpnsopr-agent.env
  local binary=/usr/local/lib/vpnsopr/vpnsopr-agent
  local mode=keep container='' names path name expected reply mounts
  local -a services=() files=(runtime)
  [[ $# -le 1 ]] || fail 'Usage: uninstall.sh [--dry-run|--purge]'
  case "${1:-}" in
    --dry-run) mode=preview ;;
    --purge) mode=purge ;;
    '') ;;
    *) fail 'Usage: uninstall.sh [--dry-run|--purge]' ;;
  esac
  [[ $EUID == 0 ]] || fail 'Run with sudo bash'
  [[ ! -L $root ]] || fail "Unexpected symlink: $root"
  if [[ ! -d $root ]]; then echo 'No local panel installation found.'; return 0; fi
  cd "$root"
  for path in install.lock runtime master.env data cert pki login "$agent" /usr/local/lib/vpnsopr "$binary"; do
    [[ ! -L $path ]] || fail "Unexpected symlink: $path"
  done
  exec 9>>install.lock
  flock -n 9 || fail 'Installer lock unavailable. Wait and retry. Do not delete install.lock.'
  if [[ ! -f master.env && ! -d runtime ]]; then
    echo 'No managed panel found. Nothing removed.'
    return 0
  fi
  if [[ -f master.env ]]; then
    grep -Eq '^DATABASE_URL=sqlite:////(opt/vpnsopr/)?data/panel[.]db$' master.env ||
      fail 'Unknown database configuration. Stopping.'
  fi
  if [[ -d runtime ]]; then
    [[ -f runtime/app/main.py && -f runtime/vpnsopr-agent ]] || fail 'Unknown runtime directory.'
  fi
  if [[ -e $agent || -e $binary || -e $units/vpnsopr-agent.service ]]; then
    [[ -f master.env && -f $agent ]] &&
      grep -Fxq "VPNSOPR_TLS_CERT=$root/pki/agent.crt" "$agent" ||
      fail 'Cannot confirm local agent ownership.'
    files+=("$binary")
  fi
  for name in vpnsopr-master.service vpnsopr-agent.service; do
    path=$units/$name
    [[ ! -L $path ]] || fail "Unexpected symlink: $path"
    [[ -f $path ]] || continue
    expected="ExecStart=$binary"
    if [[ $name == vpnsopr-master.service ]]; then
      expected="ExecStart=$root/runtime/python/bin/python3 -m uvicorn app.main:app"
    fi
    grep -Fq "$expected" "$path" || fail "Unrecognized unit: $path"
    services+=("$name")
  done

  if [[ -d src ]] || { [[ -f master.env ]] && grep -Fxq 'DATABASE_URL=sqlite:////data/panel.db' master.env; }; then
    # Never act on a remote Docker context.
    local -a docker_cmd=(docker --host unix:///var/run/docker.sock)
    names=$("${docker_cmd[@]}" container ls -a --format '{{.Names}}') ||
      fail 'Cannot verify local Docker state. Check systemctl status docker.'
    if grep -Fxq vpnsopr-master <<<"$names"; then
      container=$("${docker_cmd[@]}" inspect --type container -f '{{.Id}}' vpnsopr-master)
      [[ $("${docker_cmd[@]}" inspect -f '{{.Config.Image}}' "$container") == vpnsopr:local ]] ||
        fail 'Unexpected Docker image.'
      mounts=$("${docker_cmd[@]}" inspect -f '{{range .Mounts}}{{println .Source .Destination}}{{end}}' "$container")
      grep -Fxq "$root/data /data" <<<"$mounts" || fail 'Unexpected Docker mount.'
    fi
  fi
  if [[ $mode == purge ]]; then files+=(data cert pki login "$agent" master.env); fi
  mounts=$(findmnt -rn -o TARGET)
  for path in "${files[@]}"; do
    [[ $path == /* ]] || path=$root/$path
    if grep -Fxq "$path" <<<"$mounts" || grep -Fq "$path/" <<<"$mounts"; then
      fail "Mounted filesystem under $path. Stopping."
    fi
  done
  echo "Directory: $root"
  if (( ${#services[@]} )); then echo "Stop and remove: ${services[*]}"; fi
  if [[ -n $container ]]; then echo 'Stop and remove Docker container vpnsopr-master'; fi
  echo "Removal targets: ${files[*]}"
  echo 'Backups, source checkout, Docker images, system account and network settings are retained.'
  if [[ $mode == preview ]]; then echo 'Preview only. No removal.'; return 0; fi
  expected=REMOVE
  if [[ $mode == purge ]]; then
    echo 'WARNING: deletes local panel data, keys, certificates and credentials permanently.'
    expected='PURGE VPNSOPR'
  else
    echo 'Panel data, credentials and keys will be retained.'
  fi
  printf 'Type %s to proceed: ' "$expected" >/dev/tty
  IFS= read -r reply </dev/tty || fail 'Cancelled.'
  [[ $reply == "$expected" ]] || fail 'Cancelled.'

  if [[ -n $container ]]; then
    "${docker_cmd[@]}" stop "$container"
    "${docker_cmd[@]}" rm "$container"
  fi
  for name in "${services[@]}"; do
    systemctl disable --now "$name"
    rm -f -- "$units/$name"
  done
  if (( ${#services[@]} )); then systemctl daemon-reload; fi
  rm -rf --one-file-system -- "${files[@]}"
  echo 'VPNSOPR removal finished.'
}

main "$@"
