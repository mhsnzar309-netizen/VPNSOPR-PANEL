#!/usr/bin/env sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
cd "$script_dir"
target_arch=${GOARCH:-amd64}
mkdir -p dist
GOOS=linux GOARCH="$target_arch" CGO_ENABLED=0 go build \
	-buildvcs=false -trimpath -ldflags='-s -w' \
  -o dist/vpnsopr-agent ./cmd/vpnsopr-agent
echo "Built dist/vpnsopr-agent for linux/$target_arch"
