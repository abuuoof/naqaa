// Package core ties the DNS server, the lists, the network settings and the
// local control API together. It is what the Windows service runs.
package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"naqaa/internal/filter"
	"naqaa/internal/netcfg"
	"naqaa/internal/resolver"
	"naqaa/internal/vpn"
)

// Options configures an App.
type Options struct {
	DataDir  string
	DNS      []string // listen addresses, the first one is required
	HTTP     string
	Lists    embed.FS // assets/lists/*.gz shipped with the program
	UI       fs.FS
	Notes    fs.FS // notes/<version>.md, what changed in each version
	Version  string
	ManageOS bool               // change the network settings of this computer
	Upstream resolver.Exchanger // replaces all upstreams, for tests
	Setup    string             // where a new setup file is kept; only administrators may write there
	Install  func(setup string) error
	Cover    func(dir string) (Cover, error) // starts a connection that hides the address of the phones; nil if there is none
}

// Runtime is written to disk so that the window can find the service.
type Runtime struct {
	Addr    string `json:"addr"`
	Token   string `json:"token"`
	Version string `json:"version"`
}

// App is the running service.
type App struct {
	opt    Options
	token  string
	dns    *resolver.Server
	stats  *stats
	jobs   jobs
	vpn    *vpn.VPN
	client *http.Client // resolves names through our own upstreams
	web    *http.Server
	stop   chan struct{}
	done   sync.WaitGroup

	netMu sync.Mutex         // serialises changes to the adapters
	tries map[string]attempt // per adapter, guarded by netMu

	mu        sync.Mutex
	cfg       Config
	bound     []string
	paused    time.Time
	rules     int
	lists     map[string]listInfo
	updating  bool
	netErr    string
	adapters  []netcfg.Adapter
	rate      [2]float64
	extension *extInfo
	buildMu   sync.Mutex
	locked    bool // the services were locked when the policy was built

	pinMu     sync.Mutex // guards the two fields below
	pinFails  int
	pinLast   time.Time
	openUntil time.Time // the settings are unlocked until then, guarded by mu

	upMu       sync.Mutex // one update at a time
	update     updateInfo
	release    release
	windowSeen time.Time
	ph         phones

	hideSeen time.Time // the last sign of the process that hides the address of all browsers
}

// attempt slows down when Windows or another program keeps undoing our change.
type attempt struct {
	n    int
	last time.Time
}

type listInfo struct {
	Rules   int       `json:"rules"`
	Updated time.Time `json:"updated"`
	Error   string    `json:"error"`
}

type extInfo struct {
	Version string    `json:"version"`
	Browser string    `json:"browser"`
	Privacy bool      `json:"privacy"`
	Seen    time.Time `json:"seen"`
}

// Start brings everything up. The computer's DNS is only redirected after our
// own server has proven that it answers.
func Start(opt Options) (*App, error) {
	if err := os.MkdirAll(opt.DataDir, 0o755); err != nil {
		return nil, err
	}
	a := &App{opt: opt, stop: make(chan struct{}), lists: map[string]listInfo{}, tries: map[string]attempt{}}
	a.cfg = loadConfig(a.path("config.json"))
	a.stats = newStats(opt.DataDir, a.cfg.KeepLog)
	// Keep the token across restarts, so an open window survives one.
	var old Runtime
	if readJSON(a.path("runtime.json"), &old) == nil && len(old.Token) == 48 {
		a.token = old.Token
	} else {
		b := make([]byte, 24)
		rand.Read(b)
		a.token = hex.EncodeToString(b)
	}

	a.dns = resolver.New(&resolver.Policy{Engine: filter.Build(nil, nil), Pool: resolver.NewPool(nil, nil)})
	a.dns.OnEvent = a.stats.add
	a.client = a.newClient()
	a.vpn = vpn.New(vpn.Options{File: a.path("vpn.dat"), Changed: a.newRoute, DNS: a.ownDNS})
	a.rebuild()

	if err := a.serveHTTP(); err != nil {
		return nil, err
	}
	bound, err := a.dns.Listen(opt.DNS...)
	a.mu.Lock()
	a.bound = bound
	if err != nil {
		a.netErr = "منفذ DNS (53) مشغول ببرنامج ثاني على جهازك. أغلق البرنامج أو أعد تشغيل الجهاز."
		log.Print(err)
	}
	a.mu.Unlock()
	a.applyNetwork()
	a.vpn.Resume()
	a.done.Add(1)
	go a.loop()
	if a.config().Phones {
		go a.startPhoneLink()
	}
	return a, nil
}

// Stop restores the computer's DNS and shuts down.
func (a *App) Stop() {
	close(a.stop)
	a.vpn.Close()
	a.stopPhoneLink()
	if a.opt.ManageOS {
		a.netMu.Lock()
		if err := RestoreDNS(a.opt.DataDir); err != nil {
			log.Print("restore: ", err)
		}
		a.netMu.Unlock()
	}
	a.done.Wait()
	a.dns.Close()
	a.web.Close()
	a.stats.save()
}

func (a *App) path(name string) string { return filepath.Join(a.opt.DataDir, name) }

func (a *App) loop() {
	defer a.done.Done()
	watch := time.NewTicker(4 * time.Second)
	save := time.NewTicker(time.Minute)
	defer watch.Stop()
	defer save.Stop()
	first := time.After(20 * time.Second)
	for {
		select {
		case <-a.stop:
			return
		case <-watch.C:
			a.applyNetwork()
		case <-first:
			go a.updateLists(false)
		case <-save.C:
			a.stats.save()
			go a.followHours()
			go a.updateLists(false)
			go a.upgrade(false, false)
		}
	}
}

func (a *App) config() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.clone()
}

// change edits, validates and saves the configuration.
func (a *App) change(f func(*Config) error) error {
	a.mu.Lock()
	c := a.cfg.clone()
	if err := f(&c); err != nil {
		a.mu.Unlock()
		return err
	}
	if err := writeJSON(a.path("config.json"), c); err != nil {
		a.mu.Unlock()
		return err
	}
	a.cfg = c
	a.mu.Unlock()
	return nil
}

func (a *App) isPaused() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.cfg.Enabled || time.Now().Before(a.paused)
}

// ---- lists

func (a *App) open(id string) (*filter.List, time.Time, error) {
	if f, err := os.Open(a.path("lists/" + id + ".gz")); err == nil {
		defer f.Close()
		st, _ := f.Stat()
		if l, err := filter.ParseGzip(id, f); err == nil {
			return l, st.ModTime(), nil
		}
	}
	f, err := a.opt.Lists.Open("assets/lists/" + id + ".gz")
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	l, err := filter.ParseGzip(id, f)
	return l, time.Time{}, err
}

func (a *App) enabledSources(c Config) []Source {
	var out []Source
	for _, s := range Catalog {
		if c.Lists[s.ID] {
			out = append(out, s)
		}
	}
	for _, u := range c.Custom {
		if c.Lists[u.ID] {
			out = append(out, Source{ID: u.ID, Name: u.Name, URLs: []string{u.URL}})
		}
	}
	return out
}

// rebuild loads the enabled lists and swaps in a new policy.
func (a *App) rebuild() {
	a.buildMu.Lock()
	defer a.buildMu.Unlock()
	c := a.config()
	lock := c.Hours.lock(time.Now())
	var lists []*filter.List
	info := map[string]listInfo{}
	a.mu.Lock()
	for k, v := range a.lists {
		info[k] = v
	}
	a.mu.Unlock()
	for _, s := range a.enabledSources(c) {
		i := info[s.ID]
		l, when, err := a.open(s.ID)
		if err != nil {
			info[s.ID] = i // not downloaded yet
			continue
		}
		i.Rules, i.Updated = l.Rules, when
		info[s.ID] = i
		lists = append(lists, l)
	}
	for _, s := range Services {
		if lock && c.Services[s.ID] {
			l, _ := filter.Parse("service:"+s.ID, strings.NewReader("||"+strings.Join(s.Domains, "^\n||")+"^\n"))
			lists = append([]*filter.List{l}, lists...)
		}
	}
	e := filter.Build(lists, c.Rules)
	a.mu.Lock()
	a.lists, a.rules, a.locked = info, e.Size(), lock
	a.mu.Unlock()
	a.dns.SetPolicy(&resolver.Policy{Engine: e, Pool: a.pool(c), Local: a.localServers, SafeSearch: c.SafeSearch, Paused: a.isPaused}, true)
	debug.FreeOSMemory()
	if a.opt.ManageOS {
		netcfg.FlushCache()
	}
}

// followHours locks and unlocks the services when their time comes.
func (a *App) followHours() {
	a.mu.Lock()
	due := a.cfg.Hours.lock(time.Now()) != a.locked
	a.mu.Unlock()
	if due {
		a.rebuild()
		a.refresh()
	}
}

func (a *App) pool(c Config) *resolver.Pool {
	if a.opt.Upstream != nil {
		return resolver.NewPool([]resolver.Exchanger{a.opt.Upstream}, nil)
	}
	var ups []resolver.Exchanger
	add := func(x resolver.Exchanger, err error) {
		if err == nil {
			ups = append(ups, x)
		} else {
			log.Print(err)
		}
	}
	for _, id := range c.Upstreams {
		if id == "custom" {
			add(customUpstream(c.CustomDNS))
			continue
		}
		p, ok := resolver.ProviderByID(id)
		if !ok {
			continue
		}
		if c.Encrypted || len(p.Plain) == 0 {
			add(resolver.NewDoH(p.Name, p.DoH, p.DoHIPs, nil, nil))
		} else {
			add(resolver.NewPlain(p.Name, p.Plain[0]), nil)
		}
	}
	return resolver.NewPool(ups, a.localServers)
}

func customUpstream(s string) (resolver.Exchanger, error) {
	s = strings.TrimSpace(s)
	if net.ParseIP(s) != nil {
		return resolver.NewPlain("DNS مخصص", s), nil
	}
	return resolver.NewDoH("DNS مخصص", s, nil, bootstrap, nil)
}

// bootstrap finds the address of a custom DoH server without using ourselves.
func bootstrap(ctx context.Context, host string) ([]string, error) {
	p, _ := resolver.ProviderByID("cloudflare")
	d, _ := resolver.NewDoH(p.Name, p.DoH, p.DoHIPs, nil, nil)
	q := new(dns.Msg)
	q.SetQuestion(dns.Fqdn(host), dns.TypeA)
	r, err := d.Exchange(ctx, q)
	if err != nil {
		return nil, err
	}
	var ips []string
	for _, rr := range r.Answer {
		if x, ok := rr.(*dns.A); ok {
			ips = append(ips, x.A.String())
		}
	}
	if len(ips) == 0 {
		return nil, errors.New("no address for " + host)
	}
	return ips, nil
}

// localServers is the network's own DNS: for printers, NAS and router names,
// for hotel login pages, and as a last resort when encrypted DNS is blocked.
func (a *App) localServers() []resolver.Exchanger {
	a.mu.Lock()
	ads := a.adapters
	a.mu.Unlock()
	var out []resolver.Exchanger
	if a.vpn.Active() {
		return out // the provider's own server would learn every name
	}
	seen := map[string]bool{}
	for _, ad := range ads {
		for _, s := range netcfg.AutoServers(ad) {
			if !seen[s] {
				seen[s] = true
				out = append(out, resolver.NewPlain("DNS الشبكة", s))
			}
		}
	}
	return out
}

// ownDNS keeps the filter working inside the VPN.
func (a *App) ownDNS() []netip.Addr {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []netip.Addr
	for _, b := range a.bound {
		if p, err := netip.ParseAddrPort(b); err == nil {
			out = append(out, p.Addr())
		}
	}
	return out
}

// newRoute lets go of connections that began on another way out.
func (a *App) newRoute() {
	a.client.CloseIdleConnections()
	p := *a.dns.Policy()
	p.Pool = a.pool(a.config())
	a.dns.SetPolicy(&p, false)
}

func (a *App) newClient() *http.Client {
	d := &net.Dialer{Timeout: 8 * time.Second}
	tr := &http.Transport{
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: 8 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := a.dns.LookupIPs(ctx, host)
			if err != nil {
				return nil, err
			}
			var c net.Conn
			for _, ip := range ips {
				if c, err = d.DialContext(ctx, network, net.JoinHostPort(ip, port)); err == nil {
					return c, nil
				}
			}
			return nil, err
		},
	}
	if !a.opt.ManageOS {
		tr.Proxy = http.ProxyFromEnvironment
		tr.DialContext = nil
	}
	return &http.Client{Transport: tr}
}

const maxList = 40 << 20

func (a *App) download(ctx context.Context, u string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxList+1))
	if err == nil && len(b) > maxList {
		err = errors.New("القائمة أكبر من الحد المسموح")
	}
	return b, err
}

// fetch downloads a source, checks that it really is a blocklist and stores it.
func (a *App) fetch(s Source) error {
	var all bytes.Buffer
	for _, u := range s.URLs {
		b, err := a.download(context.Background(), u)
		if err != nil {
			// The same repository is mirrored on a CDN.
			alt := strings.Replace(u, "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/", "https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/", 1)
			if alt == u {
				return err
			}
			if b, err = a.download(context.Background(), alt); err != nil {
				return err
			}
		}
		all.Write(b)
		all.WriteByte('\n')
	}
	l, err := filter.Parse(s.ID, bytes.NewReader(all.Bytes()))
	if err != nil {
		return err
	}
	if l.Rules == 0 || l.Skipped > l.Rules {
		return errors.New("الرابط ما يحتوي على قائمة حجب صالحة")
	}
	var z bytes.Buffer
	w, _ := gzip.NewWriterLevel(&z, gzip.BestSpeed)
	w.Write(all.Bytes())
	w.Close()
	return writeFile(a.path("lists/"+s.ID+".gz"), z.Bytes())
}

// updateLists refreshes lists older than a day, or all enabled ones when forced.
func (a *App) updateLists(force bool) error {
	a.mu.Lock()
	if a.updating {
		a.mu.Unlock()
		return nil
	}
	a.updating = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.updating = false
		a.mu.Unlock()
	}()
	changed := false
	var firstErr error
	for _, s := range a.enabledSources(a.config()) {
		st, err := os.Stat(a.path("lists/" + s.ID + ".gz"))
		if !force && err == nil && time.Since(st.ModTime()) < 24*time.Hour {
			continue
		}
		a.mu.Lock()
		i := a.lists[s.ID]
		a.mu.Unlock()
		if !force && i.Error != "" && time.Now().Minute()%15 != 0 {
			continue // do not hammer a server that is down
		}
		i.Error = ""
		if err := a.fetch(s); err != nil {
			log.Printf("list %s: %v", s.ID, err)
			i.Error = "تعذّر التحديث: " + shorten(err)
			firstErr = err
		} else {
			changed = true
		}
		a.mu.Lock()
		a.lists[s.ID] = i
		a.mu.Unlock()
	}
	if changed {
		a.rebuild()
	}
	return firstErr
}

func shorten(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	s := err.Error()
	if len(s) > 120 {
		s = s[:120]
	}
	return strings.ToValidUTF8(s, "")
}

// ---- network

// selfTest makes sure our server answers before the computer depends on it.
func (a *App) selfTest() error {
	a.mu.Lock()
	bound := a.bound
	a.mu.Unlock()
	if len(bound) == 0 {
		return errors.New("DNS server is not running")
	}
	q := new(dns.Msg)
	q.SetQuestion("localhost.", dns.TypeA)
	c := &dns.Client{Timeout: 2 * time.Second}
	r, _, err := c.Exchange(q, bound[0])
	if err == nil && len(r.Answer) != 1 {
		err = errors.New("unexpected self-test answer")
	}
	return err
}

// applyNetwork keeps every connected adapter in the wanted state. It runs
// every few seconds, so a new Wi-Fi network is covered as soon as it connects.
func (a *App) applyNetwork() {
	if !a.opt.ManageOS {
		return
	}
	a.netMu.Lock()
	defer a.netMu.Unlock()
	select {
	case <-a.stop:
		return
	default:
	}
	ads, err := netcfg.Adapters()
	if err != nil {
		log.Print("adapters: ", err)
		return
	}
	a.mu.Lock()
	a.measure(ads)
	enabled, bound := a.cfg.Enabled, a.bound
	a.mu.Unlock()
	if len(bound) == 0 {
		return
	}
	file := a.path("dns-backup.json")
	backups := map[string]netcfg.Backup{}
	readJSON(file, &backups)

	if !enabled {
		for _, ad := range ads {
			if _, saved := backups[ad.GUID]; saved || usesSelf(ad) {
				RestoreDNS(a.opt.DataDir)
				break
			}
		}
		return
	}
	v6 := false
	for _, b := range bound {
		v6 = v6 || strings.HasPrefix(b, "[::1]")
	}
	changed, tested, problem := false, false, ""
	for _, ad := range ads {
		if pointsToSelf(ad, v6) {
			delete(a.tries, ad.GUID)
			continue
		}
		t := a.tries[ad.GUID]
		if t.n >= 4 {
			problem = "برنامج ثاني (غالبًا VPN أو مضاد فيروسات) يغيّر DNS للشبكة " + ad.Name
			if time.Since(t.last) < time.Minute {
				continue
			}
		}
		a.tries[ad.GUID] = attempt{t.n + 1, time.Now()}
		if !tested {
			if err := a.selfTest(); err != nil {
				log.Print("self test: ", err)
				problem = "محرك الحجب ما استجاب، فتركنا إعدادات الشبكة مثل ما هي."
				break
			}
			tested = true
		}
		// Save first: after this point a crash can still be undone.
		if b := netcfg.ReadBackup(ad); b != (netcfg.Backup{}) || backups[ad.GUID] == (netcfg.Backup{}) {
			backups[ad.GUID] = b
			if err := writeJSON(file, backups); err != nil {
				problem = "تعذّر حفظ إعدادات الشبكة الأصلية، فما غيّرنا شي."
				break
			}
		}
		if err := netcfg.PointToSelf(ad, v6); err != nil {
			log.Print("set DNS: ", err)
			problem = "ويندوز رفض تغيير DNS للشبكة " + ad.Name
			continue
		}
		changed = true
	}
	if changed {
		netcfg.FlushCache()
		ads, _ = netcfg.Adapters()
	}
	a.mu.Lock()
	a.adapters, a.netErr = ads, problem
	a.mu.Unlock()
}

func pointsToSelf(ad netcfg.Adapter, v6 bool) bool {
	if len(ad.DNS) == 0 {
		return false
	}
	for _, d := range ad.DNS {
		// fec0:: addresses are placeholders Windows shows when IPv6 has no DNS.
		if d != "127.0.0.1" && d != "::1" && !strings.HasPrefix(d, "fec0:") && (v6 || !strings.Contains(d, ":")) {
			return false
		}
	}
	return usesSelf(ad)
}

var lastMeasure time.Time

// measure computes the current traffic rate. The caller holds a.mu.
func (a *App) measure(ads []netcfg.Adapter) {
	sum := func(xs []netcfg.Adapter) (rx, tx uint64) {
		for _, x := range xs {
			rx, tx = rx+x.Rx, tx+x.Tx
		}
		return
	}
	now := time.Now()
	r0, t0 := sum(a.adapters)
	r1, t1 := sum(ads)
	a.rate = [2]float64{}
	if s := now.Sub(lastMeasure).Seconds(); len(a.adapters) == len(ads) && r1 >= r0 && t1 >= t0 && s > 0.5 && s < 60 {
		a.rate = [2]float64{float64(r1-r0) / s, float64(t1-t0) / s}
	}
	a.adapters, lastMeasure = ads, now
}
