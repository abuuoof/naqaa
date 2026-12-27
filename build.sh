#!/bin/sh
# Builds out/Naqaa-Setup.exe. Needs Go, Node, zip and makensis.
set -e
cd "$(dirname "$0")"
[ -d extension/node_modules ] || (cd extension && npm ci)
(cd extension && node build.mjs && cd dist && rm -f ../../assets/extension.zip && zip -qr -9 ../../assets/extension.zip .)
go run ./winres
mkdir -p out
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o out/Naqaa.exe .
cd installer && makensis -V2 -INPUTCHARSET UTF8 -DEXE=../out/Naqaa.exe -DOUT=../out/Naqaa-Setup.exe naqaa.nsi
