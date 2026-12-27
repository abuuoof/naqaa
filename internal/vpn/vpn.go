package vpn

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Minutes are the choices for the automatic change; 0 is off.
var Minutes = []int{0, 5, 10, 30}

// Times, shorter in tests.
var (
	answer = 12 * time.Second  // a server that has not answered by then is skipped
	stale  = 200 * time.Second // with keepalives, a living server is heard at least this often
	again  = 10 * time.Second  // between two rounds in which no server answered
	look   = time.Second
)

// link is the network adapter.
type link interface {
	Use(Server, netip.AddrPort) error // moves to a server
	Heard() (time.Time, error)        // the last handshake
	Route(dns []netip.Addr) error     // sends the computer's traffic through it
	Close() error                     // gives everything back
}

// State is what the window shows. It never holds a key.
type State struct {
	On      bool     `json:"on"`
	Phase   string   `json:"phase"` // off, connecting, changing, ready, error
	Servers []string `json:"servers"`
	Server  string   `json:"server"`
	IP      string   `json:"ip"`
	Country string   `json:"country"`
	Minutes int      `json:"minutes"`
	Until   int64    `json:"until"`
	Closed  bool     `json:"closed"` // the computer waits, instead of going out with its own address
	Error   string   `json:"error"`
}

type saved struct {
	On      bool     `json:"on"`
	Minutes int      `json:"minutes"`
	Next    int      `json:"next"`
	Servers []Server `json:"servers"`
}

// Options configures the VPN.
type Options struct {
	File    string              // where servers and keys are kept, sealed
	Changed func()              // the computer has a new way out
	DNS     func() []netip.Addr // for the adapter; nil means what the server's file says
}

// VPN keeps the computer behind one of the servers while it is on.
type VPN struct {
	opt  Options
	open func() (link, error)
	find func(context.Context) (ip, country string)

	mu   sync.Mutex
	s    saved
	st   State
	wake chan struct{} // the running loop should move on
	stop context.CancelFunc
	done chan struct{}

	turn sync.Mutex // one switch at a time
}

// New loads the servers. Nothing connects before Resume.
func New(o Options) *VPN { return newVPN(o, openLink, whereabouts) }

// Resume connects again when it was on before the computer or we restarted.
func (v *VPN) Resume() {
	if v.Snapshot().On {
		v.start()
	}
}

func newVPN(o Options, open func() (link, error), find func(context.Context) (string, string)) *VPN {
	v := &VPN{opt: o, open: open, find: find, wake: make(chan struct{}, 1), s: saved{Minutes: 10}, st: State{Phase: "off"}}
	if b, err := os.ReadFile(o.File); err == nil {
		if b, err = unseal(b); err == nil {
			err = json.Unmarshal(b, &v.s)
		}
		if err != nil {
			log.Print("vpn: ", err)
			v.s = saved{Minutes: 10}
		}
	}
	v.s.On = v.s.On && len(v.s.Servers) > 0
	return v
}

// save needs v.mu.
func (v *VPN) save() error {
	b, err := json.Marshal(v.s)
	if err == nil {
		b, err = seal(b)
	}
	if err != nil {
		return err
	}
	tmp := v.opt.File + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, v.opt.File)
}

// Snapshot returns the current state.
func (v *VPN) Snapshot() State {
	v.mu.Lock()
	defer v.mu.Unlock()
	s := v.st
	s.On, s.Minutes, s.Servers = v.s.On, v.s.Minutes, []string{}
	for _, x := range v.s.Servers {
		s.Servers = append(s.Servers, x.Name)
	}
	return s
}

// Active reports whether the computer's traffic goes through a server.
func (v *VPN) Active() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.st.Closed
}

func (v *VPN) set(f func(*State)) {
	v.mu.Lock()
	f(&v.st)
	v.mu.Unlock()
}

// Add takes a .conf file. A file with the same name replaces the older one.
func (v *VPN) Add(name, text string) error {
	name = strings.TrimSpace(name)
	if len(name) > 5 && strings.EqualFold(name[len(name)-5:], ".conf") {
		name = name[:len(name)-5]
	}
	if r := []rune(name); len(r) == 0 || len(r) > 60 {
		return errors.New("اسم الملف غير صالح")
	}
	s, err := Parse(name, text)
	if err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(v.s.Servers), func(x Server) bool { return x.Name == name })
	if len(list) >= 30 {
		return errors.New("الحد الأعلى 30 خادم")
	}
	old := v.s.Servers
	v.s.Servers = append(list, s)
	if err := v.save(); err != nil {
		v.s.Servers = old
		return err
	}
	return nil
}

// Remove forgets a server, and moves on if it was in use.
func (v *VPN) Remove(name string) error {
	v.mu.Lock()
	v.s.Servers = slices.DeleteFunc(slices.Clone(v.s.Servers), func(x Server) bool { return x.Name == name })
	used, empty := v.st.Server == name, len(v.s.Servers) == 0
	err := v.save()
	v.mu.Unlock()
	if empty {
		return errors.Join(err, v.Switch(false))
	}
	if used {
		v.Next()
	}
	return err
}

// SetMinutes sets how often the server changes.
func (v *VPN) SetMinutes(n int) error {
	if !slices.Contains(Minutes, n) {
		return errors.New("مدة غير صالحة")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.s.Minutes = n
	if v.st.Phase == "ready" {
		v.plan()
	}
	return v.save()
}

// plan sets the time of the next change. It needs v.mu.
func (v *VPN) plan() {
	v.st.Until = 0
	if v.s.Minutes > 0 {
		v.st.Until = time.Now().Add(time.Duration(v.s.Minutes) * time.Minute).UnixMilli()
	}
}

// Next moves to another server now.
func (v *VPN) Next() {
	select {
	case v.wake <- struct{}{}:
	default:
	}
}

// Switch turns the VPN on or off, and remembers it for the next start.
func (v *VPN) Switch(on bool) error {
	v.mu.Lock()
	if on && len(v.s.Servers) == 0 {
		v.mu.Unlock()
		return errors.New("أضف ملف خادم أول")
	}
	v.s.On = on
	err := v.save()
	v.mu.Unlock()
	if on {
		v.start()
	} else {
		v.end()
	}
	return err
}

// Close disconnects without forgetting that it was on.
func (v *VPN) Close() { v.end() }

func (v *VPN) start() {
	v.turn.Lock()
	defer v.turn.Unlock()
	if v.stop != nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	v.stop, v.done = stop, make(chan struct{})
	select {
	case <-v.wake: // an old wish
	default:
	}
	v.set(func(s *State) { *s = State{Phase: "connecting"} })
	go func(done chan struct{}) {
		defer close(done)
		v.run(ctx)
	}(v.done)
}

func (v *VPN) end() {
	v.turn.Lock()
	defer v.turn.Unlock()
	if v.stop == nil {
		return
	}
	v.stop()
	<-v.done
	v.stop = nil
	v.set(func(s *State) { *s = State{Phase: "off"} })
	v.opt.Changed()
}

// pause waits, and reports false when ctx is done.
func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (v *VPN) run(ctx context.Context) {
	var l link
	for l == nil {
		var err error
		if l, err = v.open(); err != nil {
			l = nil
			log.Print("vpn adapter: ", err)
			v.set(func(s *State) {
				s.Phase, s.Error = "error", "ويندوز ما سمح بإنشاء محوّل VPN. نقاء يعيد المحاولة."
			})
			if !pause(ctx, again) {
				return
			}
		}
	}
	defer l.Close()
	hosts := map[string]netip.AddrPort{} // looked up while the names still can be
	for ctx.Err() == nil {
		s, ok := v.connect(ctx, l, hosts)
		if ctx.Err() != nil {
			return
		}
		if !ok {
			v.set(func(s *State) {
				s.Phase, s.Until, s.IP, s.Country = "error", 0, "", ""
				if s.Error = "ولا خادم رد. تأكد من الملفات أو من شبكتك."; s.Closed {
					s.Error = "انقطع الاتصال بالخوادم. النت متوقف عشان ما ينكشف عنوانك، ونقاء يعيد المحاولة."
				}
			})
			if !pause(ctx, again) {
				return
			}
			continue
		}
		dns := v.opt.DNS()
		if dns == nil {
			dns = s.DNS
		}
		// Only a server that has answered gets the computer's traffic.
		if err := l.Route(dns); err != nil {
			log.Print("vpn routes: ", err)
			v.set(func(s *State) {
				s.Phase, s.Error = "error", "ويندوز ما قبل مسار VPN. نقاء يعيد المحاولة."
			})
			if !pause(ctx, again) {
				return
			}
			continue
		}
		v.mu.Lock()
		v.st = State{Phase: "ready", Server: s.Name, Closed: true}
		v.plan()
		v.mu.Unlock()
		v.opt.Changed()
		select {
		case <-v.wake: // pressed while it was already changing
		default:
		}
		lookup, cancel := context.WithCancel(ctx)
		go func() {
			ip, country := v.find(lookup)
			v.mu.Lock()
			if lookup.Err() == nil {
				v.st.IP, v.st.Country = ip, country
			}
			v.mu.Unlock()
		}()
		v.stay(ctx, l)
		cancel()
		v.set(func(s *State) { s.Phase, s.IP, s.Country, s.Until = "changing", "", "", 0 })
	}
}

// connect tries the servers in turn, starting with the one that is due.
func (v *VPN) connect(ctx context.Context, l link, hosts map[string]netip.AddrPort) (Server, bool) {
	v.mu.Lock()
	list, at := slices.Clone(v.s.Servers), v.s.Next
	v.mu.Unlock()
	for i := range list {
		n := (at + i) % len(list)
		s := list[n]
		to, ok := hosts[s.Endpoint]
		if !ok {
			a, err := resolve(ctx, s.Endpoint)
			if err != nil {
				log.Printf("vpn: %s: %v", s.Name, err)
				continue
			}
			to = a
			hosts[s.Endpoint] = to
		}
		from := time.Now().Add(-time.Second)
		if err := l.Use(s, to); err != nil {
			log.Printf("vpn: %s: %v", s.Name, err)
			continue
		}
		for end := time.Now().Add(answer); time.Now().Before(end); {
			if t, err := l.Heard(); err == nil && t.After(from) {
				v.mu.Lock()
				v.s.Next = (n + 1) % len(list)
				v.save()
				v.mu.Unlock()
				return s, true
			}
			if !pause(ctx, answer/60) {
				return s, false
			}
		}
		log.Printf("vpn: %s does not answer", s.Name)
	}
	return Server{}, false
}

// stay returns when it is time for another server.
func (v *VPN) stay(ctx context.Context, l link) {
	t := time.NewTicker(look)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-v.wake:
			return
		case <-t.C:
			if u := v.Snapshot().Until; u > 0 && time.Now().UnixMilli() >= u {
				return
			}
			if h, err := l.Heard(); err != nil || time.Since(h) > stale {
				log.Print("vpn: the server has gone silent ", err)
				return
			}
		}
	}
}

func resolve(ctx context.Context, endpoint string) (netip.AddrPort, error) {
	if a, err := netip.ParseAddrPort(endpoint); err == nil {
		return a, nil
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		return netip.AddrPort{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return netip.AddrPort{}, err
	}
	n, err := net.LookupPort("udp", port)
	return netip.AddrPortFrom(ips[0].Unmap(), uint16(n)), err
}

// whereabouts asks which address the world sees.
func whereabouts(ctx context.Context) (ip, country string) {
	c := &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	for range 3 {
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://1.1.1.1/cdn-cgi/trace", nil)
		if r, err := c.Do(req); err == nil {
			b, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
			r.Body.Close()
			for _, l := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(l, "ip="); ok {
					if a, err := netip.ParseAddr(v); err == nil {
						ip = a.String()
					}
				}
				if v, ok := strings.CutPrefix(l, "loc="); ok && len(v) == 2 && v != "XX" && v != "T1" {
					country = v
				}
			}
			if ip != "" {
				return
			}
		}
		if !pause(ctx, 2*time.Second) {
			return
		}
	}
	return
}
