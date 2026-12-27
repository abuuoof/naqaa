package private

import (
	"bufio"
	"encoding/binary"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// country looks an address up in the tables that come with Tor, without asking anyone.
func (p *Proxy) country(s string) string {
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return ""
	}
	ip = ip.Unmap()
	file, parse := "geoip6", netip.ParseAddr
	if ip.Is4() {
		file, parse = "geoip", func(s string) (netip.Addr, error) {
			n, err := strconv.ParseUint(s, 10, 32)
			if err != nil {
				return netip.Addr{}, err
			}
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], uint32(n))
			return netip.AddrFrom4(b), nil
		}
	}
	f, err := os.Open(filepath.Join(p.opt.GeoIP, file))
	if err != nil {
		return ""
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		v := strings.Split(sc.Text(), ",")
		if len(v) != 3 {
			continue
		}
		from, err1 := parse(v[0])
		to, err2 := parse(v[1])
		if err1 == nil && err2 == nil && from.Compare(ip) <= 0 && ip.Compare(to) <= 0 {
			if v[2] == "??" {
				return ""
			}
			return v[2]
		}
	}
	return ""
}
