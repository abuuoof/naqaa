// Package vpn sends the whole computer through WireGuard servers that the
// person added, and moves from one server to the next every few minutes.
package vpn

import (
	"encoding/base64"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Server is one way out, read from a WireGuard .conf file.
type Server struct {
	Name      string         `json:"name"`
	Key       []byte         `json:"key"` // our private key
	Addresses []netip.Prefix `json:"addresses"`
	DNS       []netip.Addr   `json:"dns"`
	MTU       int            `json:"mtu"`
	Peer      []byte         `json:"peer"`
	Shared    []byte         `json:"shared"`
	Endpoint  string         `json:"endpoint"`
}

var errFile = errors.New("الملف ما هو ملف WireGuard صحيح")

// Parse reads a .conf file. Commands inside it (PostUp and so on) are ignored.
func Parse(name, text string) (Server, error) {
	s := Server{Name: name}
	section, peers, all := "", 0, false
	key := func(v string) ([]byte, error) {
		b, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(b) != 32 {
			return nil, errFile
		}
		return b, nil
	}
	for _, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		line, _, _ = strings.Cut(line, "#")
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if line[0] == '[' {
			section = strings.ToLower(line)
			if section == "[peer]" {
				peers++
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return s, errFile
		}
		v = strings.TrimSpace(v)
		var err error
		switch section + strings.ToLower(strings.TrimSpace(k)) {
		case "[interface]privatekey":
			s.Key, err = key(v)
		case "[interface]address":
			for _, x := range strings.Split(v, ",") {
				x = strings.TrimSpace(x)
				p, e := netip.ParsePrefix(x)
				if e != nil {
					a, e := netip.ParseAddr(x)
					if e != nil {
						return s, errFile
					}
					p = netip.PrefixFrom(a, a.BitLen())
				}
				s.Addresses = append(s.Addresses, p)
			}
		case "[interface]dns":
			for _, x := range strings.Split(v, ",") {
				if a, e := netip.ParseAddr(strings.TrimSpace(x)); e == nil {
					s.DNS = append(s.DNS, a)
				}
			}
		case "[interface]mtu":
			if s.MTU, err = strconv.Atoi(v); err == nil && (s.MTU < 1280 || s.MTU > 9000) {
				err = errFile
			}
		case "[peer]publickey":
			s.Peer, err = key(v)
		case "[peer]presharedkey":
			s.Shared, err = key(v)
		case "[peer]endpoint":
			var h, p string
			h, p, err = net.SplitHostPort(v)
			if n, e := strconv.ParseUint(p, 10, 16); err == nil && (e != nil || n == 0 || h == "") {
				err = errFile
			}
			s.Endpoint = v
		case "[peer]allowedips":
			for _, x := range strings.Split(v, ",") {
				all = all || strings.TrimSpace(x) == "0.0.0.0/0"
			}
		}
		if err != nil {
			return s, errFile
		}
	}
	if s.Key == nil || s.Peer == nil || s.Endpoint == "" || peers != 1 || !slices.ContainsFunc(s.Addresses, func(p netip.Prefix) bool { return p.Addr().Is4() }) {
		return s, errFile
	}
	if !all {
		return s, errors.New("هذا الملف يوصل لشبكة معيّنة فقط، وما يمرر كل الإنترنت")
	}
	return s, nil
}
