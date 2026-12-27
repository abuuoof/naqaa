// Package phone lets the owner's phones use this computer as their way to the
// internet. Naqaa joins the owner's Tailscale network as a device of its own
// and offers itself as an exit node, so that everything a phone does, at home
// or outside, arrives here, is filtered, and leaves from here: directly, or
// through a private connection with a changing address.
package phone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"tailscale.com/client/local"
	"tailscale.com/envknob"
	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnlocal"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
	"tailscale.com/types/nettype"
	"tailscale.com/wgengine/netstack"
)

const (
	logSize  = 2000 // per phone
	nameSize = 4000 // remembered addresses per phone
	udpIdle  = 2 * time.Minute
)

// Dial opens a connection to the internet.
type Dial func(ctx context.Context, network, addr string) (net.Conn, error)

// Options configures the link.
type Options struct {
	Dir     string                 // the identity of this computer and our settings
	Name    string                 // how the computer appears on the phone
	Blocked func(host string) bool // Naqaa's rules
	Direct  Dial                   // nil uses the network as it is
	Hidden  Dial                   // through the private connection, TCP only; nil if there is none
	Keep    func() bool            // whether to keep a log at all; nil means yes
	Logf    func(string, ...any)

	control string // tests use their own control server
}

// Phone is a linked device.
type Phone struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	OS      string    `json:"os"`
	Online  bool      `json:"online"`
	Active  bool      `json:"active"` // sent something in the last minute
	Seen    time.Time `json:"seen"`
	Asked   int       `json:"asked"`
	Blocked int       `json:"blocked"`
	In      int64     `json:"in"`  // bytes to the phone
	Out     int64     `json:"out"` // bytes from the phone
}

// Event is one line of a phone's log.
type Event struct {
	Seq    uint64    `json:"seq"`
	Time   time.Time `json:"time"`
	Host   string    `json:"host"`
	Port   uint16    `json:"port"`   // 0 for a question about a name
	Status string    `json:"status"` // ok, blocked, refused, error
	Hidden bool      `json:"hidden"` // left through the private connection
}

// State is what the phones page shows.
type State struct {
	Phase  string  `json:"phase"` // starting, login, approve, ready, error
	Login  string  `json:"login"` // where the owner signs in
	Name   string  `json:"name"`
	Hidden bool    `json:"hidden"`
	Error  string  `json:"error"`
	Phones []Phone `json:"phones"`
}

type settings struct {
	Hidden bool `json:"hidden"`
}

type device struct {
	Phone
	log   []Event
	names map[netip.Addr]string // what the phone was told, to name its connections
}

// Link is the running connection to the owner's phones.
type Link struct {
	opt  Options
	srv  *tsnet.Server
	lc   *local.Client
	stop context.CancelFunc

	mu      sync.Mutex
	seq     uint64
	hidden  bool
	state   State
	devices map[string]*device
	byIP    map[netip.Addr]string
	conns   map[net.Conn]struct{}
}

// Tailscale's hooks belong to the whole process, so they look up the link here.
var (
	hook    sync.Once
	current struct {
		sync.Mutex
		links []*Link
	}
)

func observe(h ipnlocal.PeerAPIHandler, _ *http.Request, r *ipnlocal.PeerAPIDNSResponse) {
	current.Lock()
	links := slices.Clone(current.links)
	current.Unlock()
	for _, l := range links {
		if h.Self().StableID() == l.self() {
			l.answered(string(h.Peer().StableID()), r.Raw)
		}
	}
}

// Start joins the network. It returns at once; State tells what is missing.
func Start(o Options) (*Link, error) {
	if o.Direct == nil {
		o.Direct = (&net.Dialer{Timeout: 15 * time.Second}).DialContext
	}
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	if o.Blocked == nil {
		o.Blocked = func(string) bool { return false }
	}
	if o.Keep == nil {
		o.Keep = func() bool { return true }
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	if err := restrict(o.Dir); err != nil { // whoever reads the key in it can pose as this computer
		return nil, err
	}
	envknob.SetNoLogsNoSupport() // nothing about the phones goes to Tailscale's log service
	hook.Do(func() { ipnlocal.HookPeerAPIDNSResponse.Add(observe) })

	l := &Link{opt: o, devices: map[string]*device{}, byIP: map[netip.Addr]string{}, conns: map[net.Conn]struct{}{}}
	l.state = State{Phase: "starting", Name: o.Name, Phones: []Phone{}}
	var s settings
	if b, err := os.ReadFile(l.file()); err == nil && json.Unmarshal(b, &s) == nil {
		l.hidden = s.Hidden // without a private connection the phones are offline, never exposed
	}
	l.srv = &tsnet.Server{Dir: filepath.Join(o.Dir, "node"), Hostname: o.Name, ControlURL: o.control, Logf: o.Logf, UserLogf: o.Logf}
	l.srv.RegisterFallbackTCPHandler(l.tcp)
	if err := l.srv.Start(); err != nil {
		l.srv.Close()
		return nil, err
	}
	fail := func(err error) (*Link, error) { l.srv.Close(); return nil, err }
	ns, ok := l.srv.Sys().Netstack.Get().(*netstack.Impl)
	if !ok {
		return fail(errors.New("Tailscale's network layer has changed"))
	}
	ns.GetUDPHandlerForFlow = l.udp
	var err error
	if l.lc, err = l.srv.LocalClient(); err != nil {
		return fail(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	l.stop = stop
	_, err = l.lc.EditPrefs(ctx, &ipn.MaskedPrefs{
		Prefs:              ipn.Prefs{AdvertiseRoutes: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")}},
		AdvertiseRoutesSet: true,
	})
	if err != nil {
		stop()
		return fail(err)
	}
	current.Lock()
	current.links = append(current.links, l)
	current.Unlock()
	go l.watch(ctx)
	return l, nil
}

// Close leaves the network; the phones have no internet until they choose
// another way or Naqaa is back.
func (l *Link) Close() {
	current.Lock()
	current.links = slices.DeleteFunc(current.links, func(x *Link) bool { return x == l })
	current.Unlock()
	l.stop()
	l.drop()
	l.srv.Close()
}

// Logout removes this computer from the owner's account.
func (l *Link) Logout(ctx context.Context) error { return l.lc.Logout(ctx) }

func (l *Link) file() string { return filepath.Join(l.opt.Dir, "phones.json") }

func (l *Link) self() (id tailcfg.StableNodeID) {
	if st, err := l.lc.StatusWithoutPeers(context.Background()); err == nil && st.Self != nil {
		id = st.Self.ID
	}
	return id
}

// SetHidden chooses how the phones leave this computer. Open connections end,
// so that nothing stays on the old way.
func (l *Link) SetHidden(on bool) error {
	if on && l.opt.Hidden == nil {
		return errors.New("no private connection")
	}
	b, _ := json.Marshal(settings{on})
	if err := os.WriteFile(l.file(), b, 0o600); err != nil {
		return err
	}
	l.mu.Lock()
	l.hidden = on
	l.mu.Unlock()
	l.drop()
	return nil
}

func (l *Link) drop() {
	l.mu.Lock()
	var all []net.Conn
	for c := range l.conns {
		all = append(all, c)
	}
	l.mu.Unlock()
	for _, c := range all {
		c.Close()
	}
}

// State describes the link and the phones.
func (l *Link) State() State {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.state
	s.Hidden = l.hidden
	s.Phones = []Phone{}
	for _, d := range l.devices {
		s.Phones = append(s.Phones, d.Phone)
	}
	slices.SortFunc(s.Phones, func(a, b Phone) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	return s
}

// Events returns a phone's log after seq, oldest first.
func (l *Link) Events(id string, seq uint64) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []Event{}
	if d := l.devices[id]; d != nil {
		for _, e := range d.log {
			if e.Seq > seq {
				out = append(out, e)
			}
		}
	}
	return out
}

// Clear empties the logs of all phones.
func (l *Link) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, d := range l.devices {
		d.log = nil
	}
}

func (l *Link) watch(ctx context.Context) {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		st, err := l.lc.Status(ctx)
		if ctx.Err() != nil {
			return
		}
		l.update(st, err)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (l *Link) update(st *ipnstate.Status, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.state.Login, l.state.Error = "", ""
	switch {
	case err != nil:
		l.state.Phase, l.state.Error = "error", err.Error()
		return
	case st.BackendState == ipn.NeedsLogin.String():
		l.state.Phase, l.state.Login = "login", st.AuthURL
	case st.BackendState == ipn.NeedsMachineAuth.String():
		l.state.Phase = "approve"
	case st.BackendState != ipn.Running.String() || st.Self == nil:
		l.state.Phase = "starting"
	case !st.Self.ExitNodeOption:
		l.state.Phase = "approve"
	default:
		l.state.Phase = "ready"
	}
	seen := map[string]bool{}
	clear(l.byIP)
	for _, p := range st.Peer {
		id := string(p.ID)
		seen[id] = true
		for _, ip := range p.TailscaleIPs {
			l.byIP[ip] = id
		}
		d := l.devices[id]
		if d == nil {
			d = &device{names: map[netip.Addr]string{}}
			l.devices[id] = d
		}
		d.ID, d.Name, d.OS, d.Online = id, p.HostName, p.OS, p.Online
		if first, _, ok := strings.Cut(p.DNSName, "."); ok && first != "" {
			d.Name = first
		}
		if p.LastSeen.After(d.Seen) {
			d.Seen = p.LastSeen
		}
		d.Active = time.Since(d.Seen) < time.Minute && d.Asked > 0
	}
	for id := range l.devices {
		if st.BackendState == ipn.Running.String() && !seen[id] {
			delete(l.devices, id)
		}
	}
}

func (l *Link) add(d *device, e Event) {
	l.seq++
	e.Seq, e.Time = l.seq, time.Now()
	d.Seen, d.Active = e.Time, true
	if e.Status == "blocked" {
		d.Blocked++
	}
	if !l.opt.Keep() {
		d.log = nil
		return
	}
	d.log = append(d.log, e)
	if len(d.log) > logSize+200 {
		d.log = slices.Clone(d.log[len(d.log)-logSize:])
	}
}

// answered notes a reply to a phone's question about a name. Tailscale asks
// Windows, Windows asks Naqaa, so the rules have been applied already.
func (l *Link) answered(id string, raw []byte) {
	m := new(dns.Msg)
	if m.Unpack(raw) != nil || len(m.Question) != 1 {
		return
	}
	host := strings.TrimSuffix(strings.ToLower(m.Question[0].Name), ".")
	blocked := l.opt.Blocked(host)
	l.mu.Lock()
	defer l.mu.Unlock()
	d := l.devices[id]
	if d == nil {
		return
	}
	d.Asked++
	for _, rr := range m.Answer {
		var ip netip.Addr
		switch a := rr.(type) {
		case *dns.A:
			ip, _ = netip.AddrFromSlice(a.A.To4())
		case *dns.AAAA:
			ip, _ = netip.AddrFromSlice(a.AAAA)
		}
		if !ip.IsValid() {
			continue
		}
		if ip.IsUnspecified() { // also blocked for what the name hides behind
			blocked = true
			continue
		}
		if len(d.names) >= nameSize {
			clear(d.names)
		}
		d.names[ip.Unmap()] = host
	}
	e := Event{Host: host, Status: "ok"}
	if blocked {
		e.Status = "blocked"
	} else if m.Rcode != dns.RcodeSuccess {
		e.Status = "error"
	}
	l.add(d, e)
}

var shared = netip.MustParsePrefix("100.64.0.0/10")

// outside reports whether an address is on the public internet. A phone gets
// no way into this computer or the home network.
func outside(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !shared.Contains(ip)
}

// admit decides about a connection and notes it.
func (l *Link) admit(src, dst netip.AddrPort, udp bool) (d *device, dial Dial, ok bool) {
	ip := dst.Addr().Unmap()
	l.mu.Lock()
	d = l.devices[l.byIP[src.Addr().Unmap()]]
	host := ""
	if d != nil {
		host = d.names[ip]
	}
	l.mu.Unlock()
	if d == nil {
		return nil, nil, false // too new; the phone tries again
	}
	blocked := host != "" && l.opt.Blocked(host) // the rules may have changed since the answer

	l.mu.Lock()
	defer l.mu.Unlock()
	e := Event{Host: host, Port: dst.Port(), Status: "ok", Hidden: l.hidden}
	if host == "" {
		e.Host = ip.String()
	}
	dial = l.opt.Direct
	if l.hidden {
		dial = l.opt.Hidden
	}
	switch {
	case blocked:
		e.Status = "blocked"
	case !outside(ip), dial == nil, l.hidden && (udp || ip.Is6()):
		e.Status = "refused" // the private connection carries TCP over IPv4; the rest must not leave openly
	}
	l.add(d, e)
	return d, dial, e.Status == "ok"
}

func (l *Link) tcp(src, dst netip.AddrPort) (func(net.Conn), bool) {
	d, dial, ok := l.admit(src, dst, false)
	if !ok {
		return nil, true
	}
	return func(c net.Conn) { l.carry(c, d, dial, "tcp", dst, 0) }, true
}

func (l *Link) udp(src, dst netip.AddrPort) (func(nettype.ConnPacketConn), bool) {
	d, dial, ok := l.admit(src, dst, true)
	if !ok {
		return nil, true
	}
	return func(c nettype.ConnPacketConn) { l.carry(c, d, dial, "udp", dst, udpIdle) }, true
}

// track lets SetHidden and Close end a connection. It fails if the way out
// changed while the connection was being made.
func (l *Link) track(c net.Conn, hidden bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hidden != hidden {
		return false
	}
	l.conns[c] = struct{}{}
	return true
}

func (l *Link) carry(in net.Conn, d *device, dial Dial, network string, dst netip.AddrPort, idle time.Duration) {
	defer in.Close()
	l.mu.Lock()
	hidden := l.hidden
	l.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	out, err := dial(ctx, network, netip.AddrPortFrom(dst.Addr().Unmap(), dst.Port()).String())
	cancel()
	if err != nil {
		l.opt.Logf("phone: %v", err)
		return
	}
	defer out.Close()
	if !l.track(out, hidden) {
		return
	}
	defer func() {
		l.mu.Lock()
		delete(l.conns, out)
		l.mu.Unlock()
	}()
	done := make(chan struct{}, 2)
	pipe := func(to, from net.Conn, n *int64) {
		buf := make([]byte, 64<<10)
		for {
			if idle > 0 {
				from.SetReadDeadline(time.Now().Add(idle))
			}
			k, err := from.Read(buf)
			if k > 0 {
				l.mu.Lock()
				*n += int64(k)
				l.mu.Unlock()
				if _, werr := to.Write(buf[:k]); werr != nil {
					break
				}
			}
			if err != nil {
				// A finished direction is passed on; the other one may still have data.
				if w, ok := to.(interface{ CloseWrite() error }); ok && errors.Is(err, io.EOF) {
					w.CloseWrite()
				} else {
					in.Close()
					out.Close()
				}
				break
			}
		}
		done <- struct{}{}
	}
	go pipe(out, in, &d.Out)
	go pipe(in, out, &d.In)
	<-done
	<-done
}

// Approve is the page where the owner allows this computer to carry the phones.
func (l *Link) Approve() string {
	return fmt.Sprintf("https://console.tailscale.com/admin/machines?q=%s", l.opt.Name)
}
