package vpn

import (
	"errors"
	"fmt"
	"net/netip"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/conf/dpapi"
	"golang.zx2c4.com/wireguard/windows/driver"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

// The adapter always has the same identity, so that Windows does not see a new
// network each time.
var adapterID = windows.GUID{Data1: 0x6e617161, Data2: 0x6121, Data3: 0x4d5a, Data4: [8]byte{0x9b, 0x1c, 0x4e, 0x61, 0x71, 0x61, 0x61, 0x01}}

// These are narrower than the usual default route, so they win over it, while
// the home network and other tunnels keep their own, narrower ones.
var everything = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/1"), netip.MustParsePrefix("128.0.0.0/1"),
	netip.MustParsePrefix("::/1"), netip.MustParsePrefix("8000::/1"),
}

// Without an address of its own family, Windows would send IPv6 past us.
var ownV6 = netip.MustParsePrefix("fd6e:6171:6161::2/128")

type adapter struct {
	a    *driver.Adapter
	luid winipcfg.LUID
	addr []netip.Prefix
}

// The driver package panics when wireguard.dll is missing or was quarantined.
func noDLL(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("wireguard.dll: %v", r)
	}
}

func openLink() (_ link, err error) {
	defer noDLL(&err)
	a, err := driver.CreateAdapter("Naqaa VPN", "Naqaa", &adapterID)
	if err != nil {
		return nil, err
	}
	return &adapter{a: a, luid: a.LUID()}, nil
}

// Remove takes the driver off the computer, unless another program uses it.
func Remove() (err error) {
	defer noDLL(&err)
	return driver.Uninstall()
}

func (l *adapter) Close() error { return l.a.Close() } // takes addresses, routes and DNS with it

func (l *adapter) Use(s Server, to netip.AddrPort) error {
	addr := append([]netip.Prefix(nil), s.Addresses...)
	v6 := false
	for _, p := range addr {
		v6 = v6 || p.Addr().Is6()
	}
	if !v6 {
		addr = append(addr, ownV6)
	}
	i := driver.Interface{Flags: driver.InterfaceHasPrivateKey | driver.InterfaceReplacePeers, PeerCount: 1}
	copy(i.PrivateKey[:], s.Key)
	// The keepalive makes it say hello at once, and shows later that it lives.
	p := driver.Peer{Flags: driver.PeerHasPublicKey | driver.PeerHasPersistentKeepalive | driver.PeerHasEndpoint | driver.PeerReplaceAllowedIPs, PersistentKeepalive: 25, AllowedIPsCount: 2}
	copy(p.PublicKey[:], s.Peer)
	if s.Shared != nil {
		p.Flags |= driver.PeerHasPresharedKey
		copy(p.PresharedKey[:], s.Shared)
	}
	if err := p.Endpoint.SetAddrPort(to); err != nil {
		return err
	}
	var b driver.ConfigBuilder
	b.Preallocate(uint32(unsafe.Sizeof(i) + unsafe.Sizeof(p) + 2*unsafe.Sizeof(driver.AllowedIP{})))
	b.AppendInterface(&i)
	b.AppendPeer(&p)
	b.AppendAllowedIP(&driver.AllowedIP{AddressFamily: windows.AF_INET})
	b.AppendAllowedIP(&driver.AllowedIP{AddressFamily: windows.AF_INET6})
	l.a.SetLogging(driver.AdapterLogOn) // until it is connected: tells why when it is not
	if err := l.a.SetConfiguration(b.Interface()); err != nil {
		return err
	}
	if err := l.a.SetAdapterState(driver.AdapterStateUp); err != nil {
		return err
	}
	if !same(l.addr, addr) {
		if err := l.luid.SetIPAddresses(addr); err != nil {
			return err
		}
		l.addr = addr
	}
	mtu := s.MTU
	if mtu == 0 {
		mtu = 1380 // leaves room for lines that carry less than usual
	}
	for _, f := range []winipcfg.AddressFamily{windows.AF_INET, windows.AF_INET6} {
		row, err := l.luid.IPInterface(f)
		if err != nil {
			if f == windows.AF_INET6 {
				continue // IPv6 is switched off on this computer
			}
			return err
		}
		row.RouterDiscoveryBehavior = winipcfg.RouterDiscoveryDisabled
		row.DadTransmits = 0
		row.UseAutomaticMetric, row.Metric = false, 0
		row.NLMTU = uint32(mtu)
		if err := row.Set(); err != nil {
			return err
		}
	}
	return nil
}

func same(a, b []netip.Prefix) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (l *adapter) Heard() (time.Time, error) {
	c, err := l.a.Configuration()
	if err != nil {
		return time.Time{}, err
	}
	if c.PeerCount == 0 || c.FirstPeer().LastHandshake == 0 {
		return time.Time{}, nil
	}
	// The driver counts in 100 ns since 1601.
	return time.Unix(0, int64(c.FirstPeer().LastHandshake-116444736000000000)*100), nil
}

func (l *adapter) Route(dns []netip.Addr) error {
	l.a.SetLogging(driver.AdapterLogOff)
	// Added one by one: replacing them would open a gap at every change.
	for _, r := range everything {
		hop := netip.IPv4Unspecified()
		if r.Addr().Is6() {
			hop = netip.IPv6Unspecified()
		}
		err := l.luid.AddRoute(r, hop, 0)
		if err != nil && !errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) {
			if r.Addr().Is6() && errors.Is(err, windows.ERROR_NOT_FOUND) {
				continue
			}
			return err
		}
	}
	for _, f := range []winipcfg.AddressFamily{windows.AF_INET, windows.AF_INET6} {
		var mine []netip.Addr
		for _, a := range dns {
			if a.Is4() == (f == windows.AF_INET) {
				mine = append(mine, a)
			}
		}
		if err := l.luid.SetDNS(f, mine, nil); err != nil && f == windows.AF_INET {
			return err
		}
	}
	return nil
}

// Only the account that sealed the servers, that of the service, can read them.
func seal(b []byte) ([]byte, error)   { return dpapi.Encrypt(b, "Naqaa VPN") }
func unseal(b []byte) ([]byte, error) { return dpapi.Decrypt(b, "Naqaa VPN") }
