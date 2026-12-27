# نقاء (Naqaa)

System-wide ad and tracker blocker for Windows 10/11 with an Arabic interface.

- `internal/resolver` DNS server: filtering, CNAME uncloaking, cache, DoH upstreams with failover
- `internal/filter` blocklist parser and matcher
- `internal/netcfg` Windows network settings, ICMP, connections, firewall
- `internal/core` service logic, measurements, local API
- `ui/` interface, shown in WebView2
- `internal/phone` the link to the owner's phones: a Tailscale exit node inside the service, with a log per phone
- `extension/` Manifest V3 browser extension on AdGuard's engine
- `installer/` NSIS setup

Build: `./build.sh`. Tests: `go test ./...` and `node test/extension.mjs`.
Emergency: `Naqaa.exe --restore` as administrator puts the original DNS back.

## Releases and updates

Set the version in `version.go`, write `notes/<version>.md` (the date, then one line per change; it also appears inside the program), push to `main`, then start the
workflow by hand: Actions > Build > Run workflow. GitHub Actions builds the setup file, installs and removes it on Windows, publishes the release, and checks that an older copy
updates itself to it.

Installed copies ask the GitHub releases of this repository every six hours. They accept only `Naqaa-Setup.exe`
from here, compare it with the SHA-256 digest that GitHub publishes, and install it while the window is closed
(or when the button is pressed). Whoever can publish a release here can run code on every computer that has
Naqaa, so protect the GitHub account. Setup files are not signed with a Windows certificate.

## VPN for the whole computer
`internal/vpn` runs a WireGuard tunnel inside the service, from `.conf` files that the person adds. Every few minutes, on request, or when a server goes silent, it moves to the next one without taking the routes down, so nothing leaves with the real address in between. DNS stays with Naqaa's filter. The home network and other tunnels (such as Tailscale) keep their own routes. Keys are sealed with DPAPI for the service account. `wireguard.sh` fetches the official signed WireGuardNT library and checks its SHA-256. "WireGuard" is a registered trademark of Jason A. Donenfeld; this product is not endorsed by the project.

## Private browser
`Naqaa.exe --private` opens Chrome, Edge or Brave with an empty profile whose only way out is a local proxy (`internal/private`) in front of Tor. The proxy applies Naqaa's rules, answers the start page `http://naqaa.localhost/`, and takes a new route every few minutes or on request. Without Tor it is offline; it never connects directly. `tor.sh` fetches the official Tor Expert Bundle and checks its SHA-256. This product is produced independently from the Tor® anonymity software and carries no guarantee from The Tor Project.
