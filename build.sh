#!/bin/sh
# Builds out/Naqaa-Setup.exe. Needs Go, Node, zip and makensis.
set -e
cd "$(dirname "$0")"
version=${VERSION:-$(sed -n 's/^var version = "\(.*\)"/\1/p' version.go)}
export VERSION="$version"
[ -d extension/node_modules ] || (cd extension && npm ci)
(cd extension && node build.mjs && cd dist && rm -f ../../assets/extension.zip && zip -qr -9 ../../assets/extension.zip .)
go run ./winres
./tor.sh
./wireguard.sh
mkdir -p out
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$version" -o out/Naqaa.exe .
cd installer && makensis -V2 -INPUTCHARSET UTF8 -DVERSION="$version" -DEXE=../out/Naqaa.exe -DTOR=../out/tor -DWG=../out/wireguard-nt -DOUT=../out/Naqaa-Setup.exe naqaa.nsi
