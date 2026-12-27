package main

import (
	"os"
	"path/filepath"
)

// privateFlags are the browser options of a private window.
func privateFlags(proxy string) []string {
	return []string{
		"--proxy-server=http://" + proxy,
		"--proxy-bypass-list=<-loopback>", // no exceptions, not even for this computer
		"--webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp", // its name in older versions
		"--disable-background-mode", "--disable-background-networking", "--disable-component-update", "--disable-sync",
		"--no-first-run", "--no-default-browser-check", "--no-pings", "--new-window",
	}
}

// prepareProfile writes the settings of an empty profile: calls inside pages
// may only use the proxy, or they would show the real address.
func prepareProfile(dir string) error {
	d := filepath.Join(dir, "Default")
	if err := os.MkdirAll(d, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d, "Preferences"), []byte(`{"webrtc":{"ip_handling_policy":"disable_non_proxied_udp","multiple_routes_enabled":false,"nonproxied_udp_enabled":false},"credentials_enable_service":false,"signin":{"allowed":false}}`), 0o600)
}
