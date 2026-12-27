// Package resolver is the DNS server: filtering, caching and encrypted upstreams.
package resolver

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"time"

	"github.com/miekg/dns"
)

// Provider is a public DNS service. DoHIPs let us reach the encrypted endpoint
// without having to resolve its name first.
type Provider struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Note   string   `json:"note"`
	DoH    string   `json:"doh"`
	DoHIPs []string `json:"-"`
	Plain  []string `json:"plain"`
}

// Providers are the built-in choices.
var Providers = []Provider{
	{"cloudflare", "Cloudflare", "سريع ومنتشر في المنطقة", "https://cloudflare-dns.com/dns-query", []string{"1.1.1.1", "1.0.0.1"}, []string{"1.1.1.1", "1.0.0.1"}},
	{"google", "Google", "ثابت وواسع الانتشار", "https://dns.google/dns-query", []string{"8.8.8.8", "8.8.4.4"}, []string{"8.8.8.8", "8.8.4.4"}},
	{"quad9", "Quad9", "يحجب المواقع الخبيثة", "https://dns.quad9.net/dns-query", []string{"9.9.9.9", "149.112.112.112"}, []string{"9.9.9.9", "149.112.112.112"}},
	{"adguard", "AdGuard", "طبقة حجب إعلانات إضافية", "https://dns.adguard-dns.com/dns-query", []string{"94.140.14.14", "94.140.15.15"}, []string{"94.140.14.14", "94.140.15.15"}},
	{"cloudflare-security", "Cloudflare للحماية", "يحجب البرمجيات الخبيثة", "https://security.cloudflare-dns.com/dns-query", []string{"1.1.1.2", "1.0.0.2"}, []string{"1.1.1.2", "1.0.0.2"}},
	{"cloudflare-family", "Cloudflare للعائلة", "يحجب الخبيث ومواقع الكبار", "https://family.cloudflare-dns.com/dns-query", []string{"1.1.1.3", "1.0.0.3"}, []string{"1.1.1.3", "1.0.0.3"}},
	{"opendns", "OpenDNS", "من Cisco", "https://doh.opendns.com/dns-query", []string{"146.112.41.2"}, []string{"208.67.222.222", "208.67.220.220"}},
	{"mullvad", "Mullvad", "تركيزه على الخصوصية", "https://dns.mullvad.net/dns-query", []string{"194.242.2.2"}, nil},
}

// ProviderByID finds a built-in provider.
func ProviderByID(id string) (Provider, bool) {
	for _, p := range Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// Exchanger sends one DNS query.
type Exchanger interface {
	Exchange(ctx context.Context, q *dns.Msg) (*dns.Msg, error)
	Name() string
}

type doh struct {
	name, url string
	client    *http.Client
}

// NewDoH builds a DNS-over-HTTPS client. With no ips, the endpoint's own name
// is resolved through lookup. roots may be nil for the system store.
func NewDoH(name, endpoint string, ips []string, lookup func(context.Context, string) ([]string, error), roots *x509.CertPool) (Exchanger, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("invalid DoH address %q", endpoint)
	}
	d := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     2 * time.Minute,
		TLSHandshakeTimeout: 4 * time.Second,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			targets := ips
			if len(targets) == 0 {
				if net.ParseIP(host) != nil {
					targets = []string{host}
				} else if lookup == nil {
					return nil, errors.New("no address for " + host)
				} else if targets, err = lookup(ctx, host); err != nil {
					return nil, err
				}
			}
			err = errors.New("no address for " + host)
			for _, ip := range targets {
				var c net.Conn
				if c, err = d.DialContext(ctx, network, net.JoinHostPort(ip, port)); err == nil {
					return c, nil
				}
			}
			return nil, err
		},
	}
	return &doh{name, endpoint, &http.Client{Transport: tr, Timeout: 6 * time.Second}}, nil
}

func (d *doh) Name() string { return d.name }

func (d *doh) Exchange(ctx context.Context, q *dns.Msg) (*dns.Msg, error) {
	m := q.Copy()
	m.Id = 0 // RFC 8484: cache-friendly, and hides nothing useful
	wire, err := m.Pack()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url, bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65535))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", d.name, resp.StatusCode)
	}
	r := new(dns.Msg)
	if err := r.Unpack(body); err != nil {
		return nil, err
	}
	r.Id = q.Id
	return r, nil
}

type plain struct{ name, addr string }

// NewPlain builds a classic UDP client that retries over TCP when truncated.
func NewPlain(name, ip string) Exchanger {
	if _, _, err := net.SplitHostPort(ip); err != nil {
		ip = net.JoinHostPort(ip, "53")
	}
	return &plain{name, ip}
}

func (p *plain) Name() string { return p.name }

func (p *plain) Exchange(ctx context.Context, q *dns.Msg) (*dns.Msg, error) {
	c := &dns.Client{Net: "udp", Timeout: 2500 * time.Millisecond, UDPSize: 1232}
	r, _, err := c.ExchangeContext(ctx, q, p.addr)
	if err == nil && r.Truncated {
		c.Net = "tcp"
		if t, _, terr := c.ExchangeContext(ctx, q, p.addr); terr == nil {
			return t, nil
		}
	}
	return r, err
}

// Pool queries the fastest upstream first and hedges to the next one when it
// is slow or fails. Fallback servers are used only when every upstream failed.
type Pool struct {
	mu       sync.Mutex
	ups      []*member
	fallback func() []Exchanger
	hedge    time.Duration
}

type member struct {
	Exchanger
	rtt   time.Duration // smoothed
	fails int
}

// NewPool creates a pool; fallback may be nil.
func NewPool(ups []Exchanger, fallback func() []Exchanger) *Pool {
	p := &Pool{fallback: fallback, hedge: 250 * time.Millisecond}
	for _, u := range ups {
		p.ups = append(p.ups, &member{Exchanger: u})
	}
	return p
}

func (p *Pool) order() []*member {
	p.mu.Lock()
	defer p.mu.Unlock()
	o := append([]*member(nil), p.ups...)
	score := map[*member]time.Duration{}
	for _, m := range o {
		score[m] = m.rtt + time.Duration(min(m.fails, 10))*500*time.Millisecond
	}
	sort.SliceStable(o, func(i, j int) bool { return score[o[i]] < score[o[j]] })
	return o
}

func (p *Pool) record(m *member, d time.Duration, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !ok {
		m.fails++
		return
	}
	m.fails = 0
	if m.rtt == 0 {
		m.rtt = d
	} else {
		m.rtt = (m.rtt*7 + d) / 8
	}
}

// Latency reports the smoothed round trip per upstream in milliseconds; -1
// marks one that is currently failing.
func (p *Pool) Latency() map[string]float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]float64{}
	for _, m := range p.ups {
		v := float64(m.rtt.Microseconds()) / 1000
		if m.fails > 2 {
			v = -1
		}
		out[m.Name()] = v
	}
	return out
}

type answer struct {
	msg *dns.Msg
	via string
	err error
}

// Exchange resolves q and names the upstream that answered.
func (p *Pool) Exchange(ctx context.Context, q *dns.Msg) (*dns.Msg, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ms := p.order()
	ch := make(chan answer, len(ms))
	next, inflight := 0, 0
	launch := func() {
		m := ms[next]
		next++
		inflight++
		go func() {
			t := time.Now()
			r, err := m.Exchange(ctx, q)
			if err == nil && r.Rcode == dns.RcodeServerFailure {
				err = errors.New("SERVFAIL")
			}
			// A query cancelled because another upstream won says nothing about this one.
			if ctx.Err() == nil || err == nil {
				p.record(m, time.Since(t), err == nil)
			}
			ch <- answer{r, m.Name(), err}
		}()
	}
	var last answer
	last.err = errors.New("no upstream configured")
	if len(ms) > 0 {
		launch()
	}
	timer := time.NewTimer(p.hedge)
	defer timer.Stop()
	for inflight > 0 {
		select {
		case a := <-ch:
			inflight--
			if a.err == nil {
				return a.msg, a.via, nil
			}
			last = a
			if next < len(ms) {
				launch()
			}
		case <-timer.C:
			if next < len(ms) {
				launch()
				timer.Reset(p.hedge)
			}
		}
	}
	if p.fallback != nil {
		fctx, fcancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer fcancel()
		for _, f := range p.fallback() {
			if r, err := f.Exchange(fctx, q); err == nil {
				return r, f.Name(), nil
			}
		}
	}
	if last.msg != nil {
		return last.msg, last.via, nil // pass a genuine SERVFAIL on
	}
	return nil, "", last.err
}
