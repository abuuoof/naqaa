//go:build windows

package netcfg

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	iphlpapi            = windows.NewLazySystemDLL("iphlpapi.dll")
	icmpCreateFile      = iphlpapi.NewProc("IcmpCreateFile")
	icmpCloseHandle     = iphlpapi.NewProc("IcmpCloseHandle")
	icmpSendEcho        = iphlpapi.NewProc("IcmpSendEcho")
	getExtendedTcpTable = iphlpapi.NewProc("GetExtendedTcpTable")
)

const (
	tcpip4 = `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\`
	tcpip6 = `SYSTEM\CurrentControlSet\Services\Tcpip6\Parameters\Interfaces\`
)

// Adapters lists connected Wi-Fi and Ethernet adapters that have a gateway.
func Adapters() ([]Adapter, error) {
	size := uint32(32 << 10)
	var buf []byte
	for {
		buf = make([]byte, size)
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_INCLUDE_GATEWAYS, 0,
			(*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			return nil, err
		}
	}
	var out []Adapter
	for a := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); a != nil; a = a.Next {
		if a.OperStatus != windows.IfOperStatusUp || a.FirstGatewayAddress == nil {
			continue
		}
		ad := Adapter{
			Index: a.IfIndex, GUID: windows.BytePtrToString(a.AdapterName),
			Name: windows.UTF16PtrToString(a.FriendlyName), Desc: windows.UTF16PtrToString(a.Description),
			Mbps: a.ReceiveLinkSpeed / 1e6,
		}
		if ad.Index == 0 {
			ad.Index = a.Ipv6IfIndex
		}
		switch a.IfType {
		case windows.IF_TYPE_IEEE80211:
			ad.Kind = "wifi"
		case windows.IF_TYPE_ETHERNET_CSMACD:
			ad.Kind = "ethernet"
		default:
			continue // VPN tunnels manage their own DNS
		}
		for u := a.FirstUnicastAddress; u != nil; u = u.Next {
			ad.IPs = append(ad.IPs, u.Address.IP().String())
		}
		for g := a.FirstGatewayAddress; g != nil; g = g.Next {
			ad.Gateways = append(ad.Gateways, g.Address.IP().String())
		}
		for d := a.FirstDnsServerAddress; d != nil; d = d.Next {
			ad.DNS = append(ad.DNS, d.Address.IP().String())
		}
		row := windows.MibIfRow2{InterfaceIndex: ad.Index}
		if windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row) == nil {
			ad.Rx, ad.Tx = row.InOctets, row.OutOctets
		}
		out = append(out, ad)
	}
	return out, nil
}

func regString(path, name string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

func splitServers(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

// ReadBackup returns the manual DNS servers of an adapter. Our own loopback
// addresses count as automatic, so a backup can never point back at us.
func ReadBackup(a Adapter) Backup {
	clean := func(s string) string {
		var keep []string
		for _, x := range splitServers(s) {
			if ip, err := netip.ParseAddr(x); err == nil && !ip.IsLoopback() {
				keep = append(keep, x)
			}
		}
		return strings.Join(keep, ",")
	}
	return Backup{V4: clean(regString(tcpip4+a.GUID, "NameServer")), V6: clean(regString(tcpip6+a.GUID, "NameServer"))}
}

// AutoServers returns the DNS servers handed out by the router.
func AutoServers(a Adapter) []string {
	var out []string
	for _, s := range splitServers(regString(tcpip4+a.GUID, "DhcpNameServer")) {
		if ip, err := netip.ParseAddr(s); err == nil && !ip.IsLoopback() {
			out = append(out, s)
		}
	}
	if len(out) == 0 { // routers almost always answer DNS themselves
		for _, g := range a.Gateways {
			if ip, err := netip.ParseAddr(g); err == nil && ip.Is4() {
				out = append(out, g)
			}
		}
	}
	return out
}

func run(name string, args ...string) error {
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", name), args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func setServers(a Adapter, family string, servers []string) error {
	n := fmt.Sprint("name=", a.Index)
	if len(servers) == 0 {
		return run("netsh.exe", "interface", family, "set", "dnsservers", n, "source=dhcp")
	}
	if err := run("netsh.exe", "interface", family, "set", "dnsservers", n, "source=static", "address="+servers[0], "register=primary", "validate=no"); err != nil {
		return err
	}
	for i, s := range servers[1:] {
		if err := run("netsh.exe", "interface", family, "add", "dnsservers", n, "address="+s, fmt.Sprint("index=", i+2), "validate=no"); err != nil {
			return err
		}
	}
	return nil
}

// PointToSelf makes the adapter use our DNS server and confirms it took effect.
func PointToSelf(a Adapter, v6 bool) error {
	if err := setServers(a, "ipv4", []string{"127.0.0.1"}); err != nil {
		return err
	}
	if got := regString(tcpip4+a.GUID, "NameServer"); got != "127.0.0.1" {
		return fmt.Errorf("Windows kept the DNS server %q on %s", got, a.Name)
	}
	if v6 {
		// Without this, a router advertising IPv6 DNS would bypass the filter.
		if err := setServers(a, "ipv6", []string{"::1"}); err != nil && hasIPv6(a) {
			return err
		}
	}
	return nil
}

func hasIPv6(a Adapter) bool {
	for _, s := range a.IPs {
		if ip, err := netip.ParseAddr(s); err == nil && ip.Is6() {
			return true
		}
	}
	return false
}

// Restore puts back what the adapter had.
func Restore(a Adapter, b Backup) error {
	e4 := setServers(a, "ipv4", splitServers(b.V4))
	e6 := setServers(a, "ipv6", splitServers(b.V6))
	if !hasIPv6(a) {
		e6 = nil
	}
	return errors.Join(e4, e6)
}

// FlushCache empties the Windows DNS cache.
func FlushCache() { run("ipconfig.exe", "/flushdns") }

// Ping sends one ICMP echo and returns the round trip in milliseconds.
func Ping(ip string, timeout time.Duration) (float64, error) {
	v4 := net.ParseIP(ip).To4()
	if v4 == nil {
		return 0, errors.New("IPv4 only")
	}
	h, _, err := icmpCreateFile.Call()
	if windows.Handle(h) == windows.InvalidHandle {
		return 0, err
	}
	defer icmpCloseHandle.Call(h)
	data := []byte("naqaa-ping-naqaa-ping-naqaa-ping")
	reply := make([]byte, 256)
	start := time.Now()
	n, _, err := icmpSendEcho.Call(h, uintptr(binary.LittleEndian.Uint32(v4)),
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0,
		uintptr(unsafe.Pointer(&reply[0])), uintptr(len(reply)), uintptr(timeout.Milliseconds()))
	took := float64(time.Since(start).Microseconds()) / 1000
	if n == 0 {
		return 0, err
	}
	// ICMP_ECHO_REPLY: Address, Status, RoundTripTime (whole milliseconds)
	if status := binary.LittleEndian.Uint32(reply[4:]); status != 0 {
		return 0, fmt.Errorf("ICMP status %d", status)
	}
	// Our own clock is finer than the reported value; trust it unless scheduling skewed it.
	if rtt := float64(binary.LittleEndian.Uint32(reply[8:])); took > rtt+2 {
		return rtt, nil
	}
	return took, nil
}

// Connections lists established TCP connections to the internet.
func Connections() ([]Conn, error) {
	var out []Conn
	names := map[uint32]string{}
	for _, fam := range []struct{ af, row, ip, ipLen, port, state, pid uintptr }{
		{windows.AF_INET, 24, 12, 4, 16, 0, 20},
		{windows.AF_INET6, 56, 24, 16, 44, 48, 52},
	} {
		size := uint32(64 << 10)
		var buf []byte
		for {
			buf = make([]byte, size)
			r, _, _ := getExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, fam.af, 5 /* TCP_TABLE_OWNER_PID_ALL */, 0)
			if r == 0 {
				break
			}
			if syscall.Errno(r) != windows.ERROR_INSUFFICIENT_BUFFER {
				return out, syscall.Errno(r)
			}
		}
		n := uintptr(binary.LittleEndian.Uint32(buf))
		for i := uintptr(0); i < n && 4+(i+1)*fam.row <= uintptr(len(buf)); i++ {
			row := buf[4+i*fam.row:]
			if binary.LittleEndian.Uint32(row[fam.state:]) != 5 { // ESTABLISHED
				continue
			}
			ip, _ := netip.AddrFromSlice(row[fam.ip : fam.ip+fam.ipLen])
			ip = ip.Unmap()
			if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
				continue
			}
			pid := binary.LittleEndian.Uint32(row[fam.pid:])
			path, ok := names[pid]
			if !ok {
				path = processPath(pid)
				names[pid] = path
			}
			out = append(out, Conn{PID: pid, Path: path, Process: filepath.Base(path), IP: ip.String(), Port: binary.BigEndian.Uint16(row[fam.port:])})
		}
	}
	return out, nil
}

func processPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "System"
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return "System"
	}
	return windows.UTF16ToString(buf[:n])
}

const fwGroup = "Naqaa app block"

// SetAppBlocked adds or removes an outbound firewall rule for a program.
func SetAppBlocked(path string, block bool) error {
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\"\r\n") || !strings.EqualFold(filepath.Ext(path), ".exe") {
		return errors.New("invalid program path")
	}
	if strings.HasPrefix(strings.ToLower(path), strings.ToLower(os.Getenv("SystemRoot"))+`\`) {
		return errors.New("هذا جزء من ويندوز، وقطع الإنترنت عنه يعطّل النظام")
	}
	if self, err := os.Executable(); err == nil && strings.EqualFold(self, path) {
		return errors.New("لا يمكن قطع الإنترنت عن نقاء نفسه")
	}
	run("netsh.exe", "advfirewall", "firewall", "delete", "rule", "name="+fwGroup, "program="+path)
	if !block {
		return nil
	}
	return run("netsh.exe", "advfirewall", "firewall", "add", "rule", "name="+fwGroup, "dir=out", "action=block", "program="+path, "enable=yes")
}

// ClearAppBlocks removes every firewall rule we created.
func ClearAppBlocks() {
	run("netsh.exe", "advfirewall", "firewall", "delete", "rule", "name="+fwGroup)
}

// UserDirs lists the local application data folder of each Windows user.
func UserDirs() []string {
	m, _ := filepath.Glob(filepath.Join(os.Getenv("SystemDrive")+`\`, "Users", "*", "AppData", "Local"))
	return m
}

// RestoreOffline repairs adapters that are not connected right now, so that a
// network joined after an uninstall does not still point at us.
func RestoreOffline(backups map[string]Backup) {
	for _, f := range []struct {
		path, self string
		pick       func(Backup) string
	}{
		{tcpip4, "127.0.0.1", func(b Backup) string { return b.V4 }},
		{tcpip6, "::1", func(b Backup) string { return b.V6 }},
	} {
		root, err := registry.OpenKey(registry.LOCAL_MACHINE, strings.TrimSuffix(f.path, `\`), registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		ids, _ := root.ReadSubKeyNames(-1)
		root.Close()
		for _, id := range ids {
			if regString(f.path+id, "NameServer") != f.self {
				continue
			}
			k, err := registry.OpenKey(registry.LOCAL_MACHINE, f.path+id, registry.SET_VALUE)
			if err != nil {
				continue
			}
			b := backups[id]
			if b == (Backup{}) {
				b = backups[strings.ToUpper(id)]
			}
			k.SetStringValue("NameServer", f.pick(b))
			k.Close()
		}
	}
}
