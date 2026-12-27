#!/bin/sh
# Fetches the official Tor Expert Bundle for Windows into out/tor. The sum is
# the one the Tor Project publishes; change both together.
set -e
cd "$(dirname "$0")"
version=16.0.4
sum=a604c095282582fb7a466a47c945715f0ea148cbe8bbfe71a070970c702dbbd9
file=tor-expert-bundle-windows-x86_64-$version.tar.gz
mkdir -p out
if ! echo "$sum  out/$file" | sha256sum -c --status 2>/dev/null; then
  curl -fsSL --retry 5 --retry-all-errors -o "out/$file" "https://archive.torproject.org/tor-package-archive/torbrowser/$version/$file"
  echo "$sum  out/$file" | sha256sum -c
fi
rm -rf out/tor && mkdir out/tor
tar xzf "out/$file" -C out/tor
