# نقاء (Naqaa)

System-wide ad and tracker blocker for Windows 10/11 with an Arabic interface.

- `internal/resolver` DNS server: filtering, CNAME uncloaking, cache, DoH upstreams with failover
- `internal/filter` blocklist parser and matcher
- `internal/netcfg` Windows network settings, ICMP, connections, firewall
- `internal/core` service logic, measurements, local API
- `ui/` interface, shown in WebView2
- `extension/` Manifest V3 browser extension on AdGuard's engine
- `installer/` NSIS setup

Build: `./build.sh`. Tests: `go test ./...` and `node test/extension.mjs`.
Emergency: `Naqaa.exe --restore` as administrator puts the original DNS back.
