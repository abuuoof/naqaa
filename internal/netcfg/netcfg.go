// Package netcfg reads and changes the operating system's network settings.
package netcfg

// Adapter is a connected physical network adapter.
type Adapter struct {
	Index    uint32   `json:"index"`
	GUID     string   `json:"guid"`
	Name     string   `json:"name"`
	Desc     string   `json:"desc"`
	Kind     string   `json:"kind"` // wifi or ethernet
	IPs      []string `json:"ips"`
	Gateways []string `json:"gateways"`
	DNS      []string `json:"dns"`
	Mbps     uint64   `json:"mbps"`
	Rx       uint64   `json:"-"`
	Tx       uint64   `json:"-"`
}

// Backup is the DNS configuration an adapter had before we touched it. An
// empty string means automatic (DHCP).
type Backup struct {
	V4 string `json:"v4"`
	V6 string `json:"v6"`
}

// Conn is one live TCP connection of a program.
type Conn struct {
	PID     uint32 `json:"pid"`
	Process string `json:"process"`
	Path    string `json:"path"`
	IP      string `json:"ip"`
	Port    uint16 `json:"port"`
}
