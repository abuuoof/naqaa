package resolver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/sync/singleflight"

	"naqaa/internal/filter"
)

// Event describes one handled query.
type Event struct {
	Seq    uint64    `json:"seq"`
	Time   time.Time `json:"time"`
	Host   string    `json:"host"`
	Type   string    `json:"type"`
	Status string    `json:"status"` // ok, cached, blocked, error, local, safe
	Source string    `json:"source"` // list ID for a block, upstream for an answer
	Rule   string    `json:"rule"`
	Ms     float64   `json:"ms"`
}

// Policy is everything that may change while the server is running.
type Policy struct {
	Engine     *filter.Engine
	Pool       *Pool
	Local      func() []Exchanger // the network's own DNS, for local names
	SafeSearch bool
	Paused     func() bool
}

// Server answers DNS queries.
type Server struct {
	policy  atomic.Pointer[Policy]
	OnEvent func(Event)

	mu    sync.Mutex
	cache map[string]*entry
	ips   map[string]string // answer IP -> hostname, to label live connections
	group singleflight.Group
	run   []*dns.Server
}

type entry struct {
	msg     *dns.Msg
	stored  time.Time
	expires time.Time
	via     string
}

const (
	blockTTL   = 60
	cacheLimit = 20000
	staleFor   = 6 * time.Hour
)

// New creates a stopped server.
func New(p *Policy) *Server {
	s := &Server{cache: map[string]*entry{}, ips: map[string]string{}}
	s.policy.Store(p)
	return s
}

// SetPolicy swaps the policy. flush drops cached answers, which is needed when
// the upstream or the rules changed.
func (s *Server) SetPolicy(p *Policy, flush bool) {
	s.policy.Store(p)
	if flush {
		s.Flush()
	}
}

// Policy returns the active policy.
func (s *Server) Policy() *Policy { return s.policy.Load() }

// Flush empties the cache.
func (s *Server) Flush() {
	s.mu.Lock()
	s.cache = map[string]*entry{}
	s.mu.Unlock()
}

// CacheSize is the number of cached answers.
func (s *Server) CacheSize() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.cache)
}

// HostFor returns the hostname that last resolved to ip.
func (s *Server) HostFor(ip string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ips[ip]
}

// Listen starts UDP and TCP on every address. It succeeds when the first
// address works; the bound addresses are returned.
func (s *Server) Listen(addrs ...string) ([]string, error) {
	var bound []string
	for i, a := range addrs {
		pc, err := net.ListenPacket("udp", a)
		if err != nil {
			if i == 0 {
				return nil, fmt.Errorf("DNS port on %s is busy: %w", a, err)
			}
			continue
		}
		srvs := []*dns.Server{{PacketConn: pc, Handler: s}}
		if ln, err := net.Listen("tcp", a); err == nil {
			srvs = append(srvs, &dns.Server{Listener: ln, Handler: s})
		} else if i == 0 {
			pc.Close()
			return nil, fmt.Errorf("DNS port on %s is busy: %w", a, err)
		}
		for _, srv := range srvs {
			s.run = append(s.run, srv)
			go srv.ActivateAndServe()
		}
		bound = append(bound, pc.LocalAddr().String())
	}
	return bound, nil
}

// Close stops listening.
func (s *Server) Close() {
	for _, r := range s.run {
		r.Shutdown()
	}
	s.run = nil
}

// ServeDNS implements dns.Handler.
func (s *Server) ServeDNS(w dns.ResponseWriter, q *dns.Msg) {
	defer func() {
		if r := recover(); r != nil { // one bad packet must never take the internet down
			m := new(dns.Msg)
			m.SetRcode(q, dns.RcodeServerFailure)
			w.WriteMsg(m)
		}
	}()
	r := s.Resolve(context.Background(), q)
	size := dns.MinMsgSize
	if o := q.IsEdns0(); o != nil {
		size = max(size, int(o.UDPSize()))
	}
	if _, tcp := w.RemoteAddr().(*net.TCPAddr); tcp {
		size = dns.MaxMsgSize
	}
	r.Truncate(size)
	w.WriteMsg(r)
}

// Resolve answers one query and reports it through OnEvent.
func (s *Server) Resolve(ctx context.Context, q *dns.Msg) *dns.Msg {
	start := time.Now()
	if len(q.Question) != 1 || q.Opcode != dns.OpcodeQuery {
		m := new(dns.Msg)
		m.SetRcode(q, dns.RcodeNotImplemented)
		return m
	}
	qu := q.Question[0]
	host := strings.TrimSuffix(strings.ToLower(qu.Name), ".")
	ev := Event{Time: start, Host: host, Type: dns.TypeToString[qu.Qtype]}
	r := s.resolve(ctx, q, host, &ev)
	r.RecursionAvailable = true
	ev.Ms = float64(time.Since(start).Microseconds()) / 1000
	if s.OnEvent != nil {
		s.OnEvent(ev)
	}
	return r
}

func (s *Server) resolve(ctx context.Context, q *dns.Msg, host string, ev *Event) *dns.Msg {
	p := s.policy.Load()
	qt := q.Question[0].Qtype
	paused := p.Paused != nil && p.Paused()

	// Tells Firefox to keep using the system resolver.
	if host == "use-application-dns.net" && !paused {
		ev.Status = "local"
		return nxdomain(q)
	}
	if isLocal(host) {
		ev.Status = "local"
		if host == "localhost" || strings.HasSuffix(host, ".localhost") {
			return address(q, "127.0.0.1", "::1")
		}
		if p.Local != nil {
			for _, x := range p.Local() {
				if r, err := x.Exchange(ctx, q); err == nil {
					ev.Source = x.Name()
					return r
				}
			}
		}
		return nxdomain(q)
	}

	var v filter.Verdict
	if !paused {
		v = p.Engine.Check(host)
		if v.Blocked {
			ev.Status, ev.Source, ev.Rule = "blocked", v.Source, v.Rule
			return blocked(q)
		}
		if p.SafeSearch {
			if target := SafeSearch(host); target != "" {
				if r := s.rewrite(ctx, p, q, target); r != nil {
					ev.Status, ev.Rule = "safe", target
					return r
				}
			}
		}
	}

	r, via, cached, err := s.lookup(ctx, p, q, host)
	if err != nil {
		ev.Status, ev.Rule = "error", err.Error()
		m := new(dns.Msg)
		m.SetRcode(q, dns.RcodeServerFailure)
		return m
	}
	// A tracker hiding behind a first-party name still reveals itself in its CNAME.
	if !paused && !v.Allowed {
		for _, rr := range r.Answer {
			c, ok := rr.(*dns.CNAME)
			if !ok {
				continue
			}
			if cv := p.Engine.Check(c.Target); cv.Blocked {
				ev.Status, ev.Source, ev.Rule = "blocked", cv.Source, "CNAME "+cv.Rule
				return blocked(q)
			}
		}
	}
	ev.Status, ev.Source = "ok", via
	if cached {
		ev.Status = "cached"
	}
	if qt == dns.TypeA || qt == dns.TypeAAAA {
		s.remember(host, r)
	}
	return r
}

func (s *Server) lookup(ctx context.Context, p *Policy, q *dns.Msg, host string) (*dns.Msg, string, bool, error) {
	do := false
	if o := q.IsEdns0(); o != nil {
		do = o.Do()
	}
	key := fmt.Sprintf("%s|%d|%d|%t|%t", host, q.Question[0].Qtype, q.Question[0].Qclass, do, q.CheckingDisabled)
	s.mu.Lock()
	e := s.cache[key]
	s.mu.Unlock()
	now := time.Now()
	if e != nil && now.Before(e.expires) {
		return e.reply(q, now), e.via, true, nil
	}
	fetch := func() (any, error) {
		up := new(dns.Msg)
		up.SetQuestion(dns.Fqdn(host), q.Question[0].Qtype)
		up.Question[0].Qclass = q.Question[0].Qclass
		up.CheckingDisabled = q.CheckingDisabled
		up.SetEdns0(1232, do)
		r, via, err := p.Pool.Exchange(context.Background(), up)
		if err != nil {
			return nil, err
		}
		n := &entry{msg: r, via: via, stored: time.Now()}
		n.expires = n.stored.Add(ttl(r))
		if s.policy.Load() == p && r.Rcode != dns.RcodeServerFailure {
			s.store(key, n)
		}
		return n, nil
	}
	if e != nil && now.Before(e.expires.Add(staleFor)) {
		go s.group.Do(key, fetch) // serve the old answer now, refresh behind it
		return e.reply(q, now), e.via, true, nil
	}
	v, err, _ := s.group.Do(key, fetch)
	if err != nil {
		return nil, "", false, err
	}
	n := v.(*entry)
	return n.reply(q, time.Now()), n.via, false, nil
}

func (s *Server) store(key string, e *entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cache) >= cacheLimit {
		drop := cacheLimit / 10
		for k, v := range s.cache {
			if drop == 0 {
				break
			}
			if time.Now().After(v.expires) || drop > cacheLimit/20 {
				delete(s.cache, k)
				drop--
			}
		}
	}
	s.cache[key] = e
}

func (s *Server) remember(host string, r *dns.Msg) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.ips) > cacheLimit {
		s.ips = map[string]string{}
	}
	for _, rr := range r.Answer {
		switch a := rr.(type) {
		case *dns.A:
			s.ips[a.A.String()] = host
		case *dns.AAAA:
			s.ips[a.AAAA.String()] = host
		}
	}
}

func (e *entry) reply(q *dns.Msg, now time.Time) *dns.Msg {
	m := e.msg.Copy()
	m.Id = q.Id
	m.Question = q.Question
	m.Response = true
	m.RecursionDesired = q.RecursionDesired
	age := uint32(now.Sub(e.stored).Seconds())
	for _, sec := range [][]dns.RR{m.Answer, m.Ns, m.Extra} {
		for _, rr := range sec {
			h := rr.Header()
			if h.Rrtype == dns.TypeOPT {
				continue
			}
			if h.Ttl > age+5 {
				h.Ttl -= age
			} else {
				h.Ttl = 5
			}
		}
	}
	// Answers must not carry an OPT record the client never asked for.
	if q.IsEdns0() == nil {
		x := m.Extra[:0]
		for _, rr := range m.Extra {
			if rr.Header().Rrtype != dns.TypeOPT {
				x = append(x, rr)
			}
		}
		m.Extra = x
	}
	return m
}

func ttl(m *dns.Msg) time.Duration {
	low := uint32(3600)
	if len(m.Answer) == 0 {
		low = 60
		for _, rr := range m.Ns {
			if soa, ok := rr.(*dns.SOA); ok {
				low = min(soa.Minttl, soa.Hdr.Ttl, 900)
			}
		}
	}
	for _, rr := range m.Answer {
		low = min(low, rr.Header().Ttl)
	}
	return time.Duration(max(low, 20)) * time.Second
}

func isLocal(host string) bool {
	if !strings.Contains(host, ".") {
		return host != ""
	}
	for _, s := range []string{".local", ".lan", ".home", ".internal", ".home.arpa", ".localdomain", ".localhost", ".10.in-addr.arpa", ".168.192.in-addr.arpa", ".254.169.in-addr.arpa", ".127.in-addr.arpa", ".d.f.ip6.arpa", ".8.e.f.ip6.arpa"} {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	if rest, ok := strings.CutSuffix(host, ".172.in-addr.arpa"); ok {
		var n int
		fmt.Sscan(rest[strings.LastIndexByte(rest, '.')+1:], &n)
		return n >= 16 && n <= 31
	}
	return false
}

func nxdomain(q *dns.Msg) *dns.Msg {
	m := new(dns.Msg)
	m.SetRcode(q, dns.RcodeNameError)
	return m
}

func blocked(q *dns.Msg) *dns.Msg {
	m := address(q, "0.0.0.0", "::")
	if len(m.Answer) == 0 {
		m.Ns = []dns.RR{&dns.SOA{
			Hdr: dns.RR_Header{Name: q.Question[0].Name, Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: blockTTL},
			Ns:  "naqaa.invalid.", Mbox: "naqaa.invalid.", Serial: 1, Refresh: 1800, Retry: 900, Expire: 604800, Minttl: blockTTL,
		}}
	}
	return m
}

func address(q *dns.Msg, v4, v6 string) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(q)
	h := dns.RR_Header{Name: q.Question[0].Name, Rrtype: q.Question[0].Qtype, Class: dns.ClassINET, Ttl: blockTTL}
	switch q.Question[0].Qtype {
	case dns.TypeA:
		m.Answer = []dns.RR{&dns.A{Hdr: h, A: net.ParseIP(v4)}}
	case dns.TypeAAAA:
		m.Answer = []dns.RR{&dns.AAAA{Hdr: h, AAAA: net.ParseIP(v6)}}
	}
	return m
}

// SafeSearch names the server that gives a search site's safe results, or nothing.
func SafeSearch(host string) string {
	switch host {
	case "www.youtube.com", "m.youtube.com", "youtubei.googleapis.com", "youtube.googleapis.com", "www.youtube-nocookie.com":
		return "restrictmoderate.youtube.com"
	case "www.bing.com", "bing.com":
		return "strict.bing.com"
	case "duckduckgo.com", "www.duckduckgo.com":
		return "safe.duckduckgo.com"
	}
	// www.google.com, www.google.ae, www.google.com.sa ...
	if rest, ok := strings.CutPrefix(strings.TrimPrefix(host, "www."), "google."); ok {
		if n := strings.Count(rest, "."); n == 0 && len(rest) <= 3 || n == 1 && len(rest) <= 6 {
			return "forcesafesearch.google.com"
		}
	}
	return ""
}

func (s *Server) rewrite(ctx context.Context, p *Policy, q *dns.Msg, target string) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(q)
	qt := q.Question[0].Qtype
	if qt != dns.TypeA && qt != dns.TypeAAAA {
		return m // no HTTPS/SVCB hints that would skip the rewrite
	}
	t := new(dns.Msg)
	t.SetQuestion(dns.Fqdn(target), qt)
	r, _, _, err := s.lookup(ctx, p, t, target)
	if err != nil {
		return nil
	}
	m.Answer = append(m.Answer, &dns.CNAME{
		Hdr:    dns.RR_Header{Name: q.Question[0].Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 300},
		Target: dns.Fqdn(target),
	})
	m.Answer = append(m.Answer, r.Answer...)
	return m
}

// LookupIPs resolves host through the upstreams, ignoring all blocking.
func (s *Server) LookupIPs(ctx context.Context, host string) ([]string, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []string{host}, nil
	}
	p := s.policy.Load()
	var out []string
	var last error
	for _, t := range []uint16{dns.TypeA, dns.TypeAAAA} {
		q := new(dns.Msg)
		q.SetQuestion(dns.Fqdn(host), t)
		r, _, _, err := s.lookup(ctx, p, q, strings.ToLower(host))
		if err != nil {
			last = err
			continue
		}
		for _, rr := range r.Answer {
			switch a := rr.(type) {
			case *dns.A:
				out = append(out, a.A.String())
			case *dns.AAAA:
				out = append(out, a.AAAA.String())
			}
		}
	}
	if len(out) == 0 {
		if last == nil {
			last = errors.New("no address found")
		}
		return nil, last
	}
	return out, nil
}
