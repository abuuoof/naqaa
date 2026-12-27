#!/bin/sh
# Fetches the official, signed WireGuardNT driver library into out/wireguard-nt.
# Version and sum are the ones that WireGuard's own Windows program builds with.
set -e
cd "$(dirname "$0")"
version=1.1
sum=dceb30a9bc4be48cce0f74160fc88a585a2c2627366e8f846fc6658f9038dace
file=wireguard-nt-$version.zip
mkdir -p out
if ! echo "$sum  out/$file" | sha256sum -c --status 2>/dev/null; then
  curl -fsSL --retry 5 --retry-all-errors -o "out/$file" "https://download.wireguard.com/wireguard-nt/$file"
  echo "$sum  out/$file" | sha256sum -c
fi
rm -rf out/wireguard-nt
unzip -q "out/$file" 'wireguard-nt/bin/amd64/*' wireguard-nt/LICENSE.txt -d out
