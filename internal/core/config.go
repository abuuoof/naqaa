package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"naqaa/internal/netcfg"
)

// Custom is a list the user added by address.
type Custom struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Config is what the user chose. It is stored as JSON.
type Config struct {
	Enabled    bool            `json:"enabled"`
	Upstreams  []string        `json:"upstreams"` // provider IDs, or "custom"
	CustomDNS  string          `json:"customDns"` // an https:// address or an IP
	Encrypted  bool            `json:"encrypted"`
	SafeSearch bool            `json:"safeSearch"`
	Lists      map[string]bool `json:"lists"`
	Custom     []Custom        `json:"custom"`
	Services   map[string]bool `json:"services"`
	Rules      map[string]bool `json:"rules"` // domain -> blocked?
	KeepLog    bool            `json:"keepLog"`
	Apps       []string        `json:"apps"` // programs without internet

	Hours Hours `json:"hours"` // when the services are locked

	PIN string `json:"pin,omitempty"` // salt and hash, never the PIN itself

	NoPrivate bool `json:"noPrivate"` // the private browser is switched off
	Privacy   bool `json:"privacy"`   // the extension also hides traces that sites could follow

	Phones bool `json:"phones"` // phones may use this computer as their way to the internet

	ManualUpdate bool `json:"manualUpdate"` // new versions wait for the person
}

// Hours limits the locked services to a part of the day, in minutes after
// midnight. It may run past midnight.
type Hours struct {
	On   bool `json:"on"`
	From int  `json:"from"`
	To   int  `json:"to"`
}

// lock reports whether the services are locked at this moment.
func (h Hours) lock(now time.Time) bool {
	if !h.On || h.From == h.To {
		return true
	}
	m := now.Hour()*60 + now.Minute()
	if h.From < h.To {
		return m >= h.From && m < h.To
	}
	return m >= h.From || m < h.To
}

func defaults() Config {
	c := Config{Enabled: true, Upstreams: []string{"cloudflare", "google"}, Encrypted: true, KeepLog: true}
	c.fill()
	for _, s := range Catalog {
		c.Lists[s.ID] = s.On
	}
	return c
}

func (c *Config) fill() {
	if c.Lists == nil {
		c.Lists = map[string]bool{}
	}
	if c.Services == nil {
		c.Services = map[string]bool{}
	}
	if c.Rules == nil {
		c.Rules = map[string]bool{}
	}
	if len(c.Upstreams) == 0 {
		c.Upstreams = []string{"cloudflare", "google"}
	}
}

func (c Config) clone() Config {
	b, _ := json.Marshal(c)
	var n Config
	json.Unmarshal(b, &n)
	n.fill()
	return n
}

// writeJSON replaces a file atomically, so a power cut cannot leave half of it.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return writeFile(path, b)
}

func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func loadConfig(path string) Config {
	c := defaults()
	saved := Config{}
	if readJSON(path, &saved) != nil {
		return c
	}
	saved.fill()
	for id, on := range c.Lists { // lists introduced by a newer version
		if _, known := saved.Lists[id]; !known {
			saved.Lists[id] = on
		}
	}
	return saved
}

// RestoreDNS puts every adapter back to its original DNS. It works without a
// running service, so it is also the emergency exit.
func RestoreDNS(dataDir string) error {
	backups := map[string]netcfg.Backup{}
	readJSON(filepath.Join(dataDir, "dns-backup.json"), &backups)
	ads, err := netcfg.Adapters()
	if err != nil {
		return err
	}
	for _, a := range ads {
		b, saved := backups[a.GUID]
		if !saved && !usesSelf(a) {
			continue
		}
		if e := netcfg.Restore(a, b); e != nil {
			err = e
			continue
		}
		delete(backups, a.GUID)
	}
	netcfg.RestoreOffline(backups)
	if err == nil {
		backups = map[string]netcfg.Backup{}
	}
	writeJSON(filepath.Join(dataDir, "dns-backup.json"), backups)
	netcfg.FlushCache()
	return err
}

func usesSelf(a netcfg.Adapter) bool {
	for _, d := range a.DNS {
		if d == "127.0.0.1" || d == "::1" {
			return true
		}
	}
	return false
}

// DefaultHTTP is where the window and the browser extension look for us.
const DefaultHTTP = "127.0.0.1:47653"
