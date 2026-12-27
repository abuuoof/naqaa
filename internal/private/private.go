// Package private runs the private browser's way to the internet: a local proxy
// that sends everything through Tor and takes a new route, and with it a new IP
// address, every few minutes. Nothing here ever connects directly, so when Tor
// is down the private browser is offline instead of exposed.
package private

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"
)

// Home is the address of the start page inside the private browser. Browsers
// treat names under localhost as trustworthy; the proxy answers it itself.
const Home = "naqaa.localhost"

// Minutes are the choices for the automatic change; 0 is off.
var Minutes = []int{0, 5, 10, 30}

const idle = 10 * time.Second // connections used more recently survive an automatic change

var checkIP = "https://check.torproject.org/api/ip"

// Verdict is what Naqaa's own rules say about an address.
type Verdict struct {
	Blocked bool
	Instead string // the safe-search server to use, or empty
}

// Options configures the proxy.
type Options struct {
	Data  string // settings and Tor's own files
	GeoIP string // directory with geoip and geoip6
	Page  fs.FS  // holds private.html, the start page
	Check func(host string) Verdict
	Retry func() // starts Tor again
}

// Proxy is a running private connection.
type Proxy struct {
	opt  Options
	ln   net.Listener
	web  *http.Server
	fwd  *httputil.ReverseProxy
	tr   *http.Transport
	stop context.CancelFunc

	mu    sync.Mutex
	st    State
	socks string // where Tor listens, empty while it does not
	route string // Tor keeps streams with different names on different routes
	conns map[*tracked]struct{}

	turn sync.Mutex // one change at a time
}

// State is what the start page shows.
type State struct {
	Phase    string `json:"phase"` // starting, changing, ready, error
	Progress int    `json:"progress"`
	Slow     bool   `json:"slow"` // Tor should have been connected by now
	IP       string `json:"ip"`
	Country  string `json:"country"`
	Minutes  int    `json:"minutes"`
	Until    int64  `json:"until"` // the next automatic change, or 0
	Blocked  int    `json:"blocked"`
	Error    string `json:"error"`
}

type settings struct {
	Minutes int `json:"minutes"`
}

// Start opens the proxy on a free port of this computer.
func Start(o Options) (*Proxy, error) {
	if err := os.MkdirAll(o.Data, 0o700); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	p := &Proxy{opt: o, ln: ln, stop: stop, conns: map[*tracked]struct{}{}, route: name(), st: State{Phase: "starting", Minutes: 10}}
	var s settings
	if b, err := os.ReadFile(p.settings()); err == nil && json.Unmarshal(b, &s) == nil && slices.Contains(Minutes, s.Minutes) {
		p.st.Minutes = s.Minutes
	}
	p.tr = &http.Transport{DialContext: p.dial, TLSHandshakeTimeout: 30 * time.Second, IdleConnTimeout: 30 * time.Second, DisableCompression: true}
	p.fwd = &httputil.ReverseProxy{
		Transport: p.tr,
		Rewrite:   func(*httputil.ProxyRequest) {}, // the address is complete, and nothing about us is added
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			http.Error(w, "نقاء: الموقع ما رد عبر الاتصال الخاص", http.StatusBadGateway)
		},
	}
	p.web = &http.Server{Handler: p, ReadHeaderTimeout: 30 * time.Second}
	go p.web.Serve(ln)
	go p.clock(ctx)
	return p, nil
}

func (p *Proxy) settings() string { return filepath.Join(p.opt.Data, "private.json") }

// Addr is where the browser finds the proxy.
func (p *Proxy) Addr() string { return p.ln.Addr().String() }

// Close ends every connection.
func (p *Proxy) Close() {
	p.stop()
	p.web.Close()
	p.drop(0)
}

func name() string {
	b := make([]byte, 12)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Snapshot returns the current state.
func (p *Proxy) Snapshot() State {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st
}

func (p *Proxy) set(f func(*State)) {
	p.mu.Lock()
	f(&p.st)
	p.mu.Unlock()
}

// Progress reports how far Tor is, from 0 to 100.
func (p *Proxy) Progress(n int) {
	p.set(func(s *State) {
		s.Progress = n
		if s.Phase == "error" {
			s.Phase, s.Error = "starting", ""
		}
	})
}

// Ready tells where Tor accepts connections.
func (p *Proxy) Ready(socks string) {
	p.mu.Lock()
	p.socks = socks
	p.st.Progress, p.st.Slow, p.st.Error = 100, false, ""
	p.mu.Unlock()
	p.Change(true)
}

// Slow marks a start that takes too long, usually on a network that blocks Tor.
func (p *Proxy) Slow() { p.set(func(s *State) { s.Slow = s.Phase == "starting" }) }

// Fail says that Tor has ended. The browser stays offline.
func (p *Proxy) Fail(text string) {
	p.mu.Lock()
	p.socks = ""
	p.st.Phase, p.st.Error, p.st.IP, p.st.Country, p.st.Until, p.st.Progress = "error", text, "", "", 0, 0
	p.mu.Unlock()
	p.drop(0)
}

// ---- changing the address

func (p *Proxy) clock(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s := p.Snapshot()
			if s.Phase == "ready" && s.Until > 0 && time.Now().UnixMilli() >= s.Until {
				p.Change(false)
			}
		}
	}
}

// Change moves to a new route. When asked for, it cuts every connection, so
// that no site sees the old address again. The automatic change spares the
// ones in use, such as a running video.
func (p *Proxy) Change(asked bool) {
	if !p.turn.TryLock() {
		return
	}
	defer p.turn.Unlock()
	old := p.Snapshot().IP
	var ip, country string
	var err error
	for range 3 { // a new route may end at the same exit
		p.mu.Lock()
		if p.socks == "" {
			p.mu.Unlock()
			return
		}
		p.route = name()
		p.st.Phase = "changing"
		p.mu.Unlock()
		p.tr.CloseIdleConnections()
		if ip, err = p.ask(); err == nil && ip != old {
			break
		}
	}
	keep := idle
	if asked {
		keep = 0
	}
	p.drop(keep)
	if err == nil {
		country = p.country(ip)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.socks == "" {
		return
	}
	// Without an answer the connection is still private, only the address is unknown.
	p.st.Phase, p.st.IP, p.st.Country = "ready", ip, country
	p.plan()
}

// plan sets the time of the next change. It needs p.mu.
func (p *Proxy) plan() {
	p.st.Until = 0
	if p.st.Minutes > 0 {
		p.st.Until = time.Now().Add(time.Duration(p.st.Minutes) * time.Minute).UnixMilli()
	}
}

func (p *Proxy) ask() (string, error) {
	tr := &http.Transport{DialContext: p.dial, DisableKeepAlives: true}
	c := &http.Client{Transport: tr, Timeout: 40 * time.Second}
	r, err := c.Get(checkIP)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	var v struct {
		IsTor bool
		IP    string
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4096)).Decode(&v); err != nil {
		return "", err
	}
	ip, err := netip.ParseAddr(v.IP)
	if err != nil || !v.IsTor {
		return "", errors.New("no address")
	}
	return ip.String(), nil
}

// ---- connections

type tracked struct {
	net.Conn
	p    *Proxy
	mu   sync.Mutex
	last time.Time
}

func (c *tracked) used(n int) {
	if n > 0 {
		c.mu.Lock()
		c.last = time.Now()
		c.mu.Unlock()
	}
}
func (c *tracked) Read(b []byte) (int, error)  { n, err := c.Conn.Read(b); c.used(n); return n, err }
func (c *tracked) Write(b []byte) (int, error) { n, err := c.Conn.Write(b); c.used(n); return n, err }
func (c *tracked) Close() error {
	c.p.mu.Lock()
	delete(c.p.conns, c)
	c.p.mu.Unlock()
	return c.Conn.Close()
}

// drop ends the connections that were not used for that long.
func (p *Proxy) drop(unused time.Duration) {
	p.mu.Lock()
	var old []*tracked
	for c := range p.conns {
		c.mu.Lock()
		if time.Since(c.last) >= unused {
			old = append(old, c)
		}
		c.mu.Unlock()
	}
	p.mu.Unlock()
	for _, c := range old {
		c.Close()
	}
}

var (
	errOffline = errors.New("the private connection is not ready")
	errLocal   = errors.New("addresses inside the network are not reachable from the private browser")
)

// dial connects through Tor, which also looks up the name. There is no other way out.
func (p *Proxy) dial(ctx context.Context, _, addr string) (net.Conn, error) {
	p.mu.Lock()
	socks, route := p.socks, p.route
	p.mu.Unlock()
	if socks == "" {
		return nil, errOffline
	}
	d, err := proxy.SOCKS5("tcp", socks, &proxy.Auth{User: route, Password: "naqaa"}, nil)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	c, err := d.(proxy.ContextDialer).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	t := &tracked{Conn: c, p: p, last: time.Now()}
	p.mu.Lock()
	gone := p.socks == ""
	if !gone {
		p.conns[t] = struct{}{}
	}
	p.mu.Unlock()
	if gone {
		c.Close()
		return nil, errOffline
	}
	return t, nil
}

// outside reports whether a host is on the public internet. Pages must not
// reach this computer or the home network through us.
func outside(host string) bool {
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		ip = ip.Unmap()
		return ip.IsGlobalUnicast() && !ip.IsPrivate() && ip.Zone() == ""
	}
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	last := h[strings.LastIndexByte(h, '.')+1:]
	if !strings.Contains(h, ".") || last == "" || last[0] >= '0' && last[0] <= '9' {
		return false // single names, and other spellings of numeric addresses
	}
	return !slices.Contains([]string{"localhost", "local", "internal", "lan", "home", "arpa"}, last)
}

// admit applies Naqaa's rules and returns the address to connect to.
func (p *Proxy) admit(host, port string) (string, bool) {
	if !outside(host) {
		return "", false
	}
	var v Verdict
	if p.opt.Check != nil {
		v = p.opt.Check(strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), "."))
	}
	if v.Blocked {
		p.set(func(s *State) { s.Blocked++ })
		return "", false
	}
	if v.Instead != "" {
		host = v.Instead
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), port), true
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.tunnel(w, r)
		return
	}
	host := r.URL.Host
	if host == "" {
		host = r.Host // asked directly instead of as a proxy
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == Home {
		p.home(w, r)
		return
	}
	if r.URL.Scheme != "http" || r.URL.Host == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	port := r.URL.Port()
	if port == "" {
		port = "80"
	}
	to, ok := p.admit(r.URL.Hostname(), port)
	if !ok {
		http.Error(w, "نقاء: هذا العنوان محجوب", http.StatusForbidden)
		return
	}
	out := r.Clone(r.Context())
	out.URL.Host = to
	out.Host = r.Host // the site's own name, also when a safe-search server answers
	p.fwd.ServeHTTP(w, out)
}

func (p *Proxy) tunnel(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	to, ok := p.admit(host, port)
	if !ok {
		http.Error(w, "blocked", http.StatusForbidden)
		return
	}
	up, err := p.dial(r.Context(), "tcp", to)
	if err != nil {
		http.Error(w, "offline", http.StatusBadGateway)
		return
	}
	defer up.Close()
	down, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer down.Close()
	down.SetDeadline(time.Time{})
	if _, err := fmt.Fprint(down, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	pipe := func(to net.Conn, from interface{ Read([]byte) (int, error) }) {
		b := make([]byte, 32<<10)
		for {
			n, err := from.Read(b)
			if n > 0 {
				if _, e := to.Write(b[:n]); e != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		done <- struct{}{}
	}
	go pipe(up, buf)
	go pipe(down, up)
	<-done
}

// ---- the start page

func (p *Proxy) home(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	path, api := strings.CutPrefix(r.URL.Path, "/api/")
	if !api {
		if r.Method != "GET" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/" {
			r = r.Clone(r.Context())
			r.URL.Path = "/private.html"
		}
		http.FileServerFS(p.opt.Page).ServeHTTP(w, r)
		return
	}
	// Other sites cannot send this header to us.
	if r.Header.Get("X-Naqaa") == "" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch r.Method + " " + path {
	case "GET state":
	case "POST new":
		go p.Change(true)
		for range 20 { // the answer already shows that it is under way
			if p.Snapshot().Phase != "ready" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	case "POST retry":
		if p.opt.Retry != nil && p.Snapshot().Phase == "error" {
			p.set(func(s *State) { s.Phase, s.Error = "starting", "" })
			go p.opt.Retry()
		}
	case "POST minutes":
		var s settings
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&s) != nil || !slices.Contains(Minutes, s.Minutes) {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		p.mu.Lock()
		p.st.Minutes = s.Minutes
		if p.st.Phase == "ready" {
			p.plan()
		}
		p.mu.Unlock()
		b, _ := json.Marshal(s)
		os.WriteFile(p.settings(), b, 0o600)
	default:
		http.NotFound(w, r)
		return
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(p.Snapshot())
}
