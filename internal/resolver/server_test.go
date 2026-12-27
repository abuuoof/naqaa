package resolver

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"

	"naqaa/internal/filter"
)

type fake struct {
	name  string
	delay time.Duration
	err   error
	calls atomic.Int32
	zone  map[string]string // name -> A or "CNAME target"
}

func (f *fake) Name() string { return f.name }
func (f *fake) Exchange(ctx context.Context, q *dns.Msg) (*dns.Msg, error) {
	f.calls.Add(1)
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if f.err != nil {
		return nil, f.err
	}
	m := new(dns.Msg)
	m.SetReply(q)
	name := q.Question[0].Name
	for {
		v, ok := f.zone[name]
		if !ok {
			break
		}
		if t, ok := strings.CutPrefix(v, "CNAME "); ok {
			rr, _ := dns.NewRR(name + " 300 IN CNAME " + t)
			m.Answer = append(m.Answer, rr)
			name = t
			continue
		}
		if q.Question[0].Qtype == dns.TypeA {
			rr, _ := dns.NewRR(name + " 300 IN A " + v)
			m.Answer = append(m.Answer, rr)
		}
		break
	}
	return m, nil
}

var zone = map[string]string{
	"site.com.": "93.184.216.34", "metrics.site.com.": "CNAME x.tracker.net.", "x.tracker.net.": "5.5.5.5",
	"forcesafesearch.google.com.": "216.239.38.120", "www.google.ae.": "1.2.3.4",
}

var hook atomic.Pointer[func(Event)]

func setup(t *testing.T, ups ...Exchanger) (*Server, string, *atomic.Bool) {
	t.Helper()
	l, _ := filter.Parse("ads", strings.NewReader("||ads.com^\n||tracker.net^\n"))
	var paused atomic.Bool
	s := New(&Policy{Engine: filter.Build([]*filter.List{l}, nil), Pool: NewPool(ups, nil), Paused: paused.Load})
	s.OnEvent = func(e Event) {
		if f := hook.Load(); f != nil {
			(*f)(e)
		}
	}
	addrs, err := s.Listen("127.0.0.1:0")
	if err != nil {
		// UDP picks a random port that TCP may not have free; retry once.
		if addrs, err = s.Listen("127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(s.Close)
	time.Sleep(50 * time.Millisecond)
	return s, addrs[0], &paused
}

func ask(t *testing.T, addr, name string, qt uint16) *dns.Msg {
	t.Helper()
	q := new(dns.Msg)
	q.SetQuestion(name, qt)
	r, _, err := new(dns.Client).Exchange(q, addr)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if r.Id != q.Id {
		t.Fatal("wrong ID")
	}
	return r
}

func ip(r *dns.Msg) string {
	for _, rr := range r.Answer {
		switch a := rr.(type) {
		case *dns.A:
			return a.A.String()
		case *dns.AAAA:
			return a.AAAA.String()
		}
	}
	return ""
}

func TestBlockAllowCachePause(t *testing.T) {
	f := &fake{name: "f", zone: zone}
	s, addr, paused := setup(t, f)
	var evs []Event
	ch := make(chan Event, 50)
	h := func(e Event) { ch <- e }
	hook.Store(&h)

	if got := ip(ask(t, addr, "banner.ads.com.", dns.TypeA)); got != "0.0.0.0" {
		t.Errorf("ad A = %q", got)
	}
	if got := ip(ask(t, addr, "banner.ads.com.", dns.TypeAAAA)); got != "::" {
		t.Errorf("ad AAAA = %q", got)
	}
	if r := ask(t, addr, "ads.com.", dns.TypeHTTPS); len(r.Answer) != 0 || len(r.Ns) != 1 {
		t.Error("HTTPS record of an ad host must be empty")
	}
	if f.calls.Load() != 0 {
		t.Error("blocked query leaked upstream")
	}
	if got := ip(ask(t, addr, "SiTe.com.", dns.TypeA)); got != "93.184.216.34" {
		t.Errorf("site = %q", got)
	}
	ask(t, addr, "site.com.", dns.TypeA)
	if f.calls.Load() != 1 {
		t.Errorf("cache missed: %d upstream calls", f.calls.Load())
	}
	if got := ip(ask(t, addr, "metrics.site.com.", dns.TypeA)); got != "0.0.0.0" {
		t.Errorf("cloaked tracker = %q", got)
	}
	paused.Store(true)
	if got := ip(ask(t, addr, "metrics.site.com.", dns.TypeA)); got != "5.5.5.5" {
		t.Errorf("paused = %q", got)
	}
	for len(evs) < 7 {
		select {
		case e := <-ch:
			evs = append(evs, e)
		case <-time.After(time.Second):
			t.Fatalf("only %d events", len(evs))
		}
	}
	hook.Store(nil)
	want := []string{"blocked", "blocked", "blocked", "ok", "cached", "blocked", "cached"}
	if len(evs) != len(want) {
		t.Fatalf("%d events", len(evs))
	}
	for i, w := range want {
		if evs[i].Status != w {
			t.Errorf("event %d (%s) = %s want %s", i, evs[i].Host, evs[i].Status, w)
		}
	}
	if s.HostFor("93.184.216.34") != "site.com" {
		t.Error("IP not labelled")
	}
}

func TestHedgeAndFailover(t *testing.T) {
	slow := &fake{name: "slow", delay: 2 * time.Second, zone: zone}
	fast := &fake{name: "fast", zone: zone}
	p := NewPool([]Exchanger{slow, fast}, nil)
	q := new(dns.Msg)
	q.SetQuestion("site.com.", dns.TypeA)
	start := time.Now()
	_, via, err := p.Exchange(context.Background(), q)
	if err != nil || via != "fast" || time.Since(start) > time.Second {
		t.Fatalf("via=%s err=%v in %v", via, err, time.Since(start))
	}
	dead := &fake{name: "dead", err: errors.New("down")}
	fb := &fake{name: "isp", zone: zone}
	p = NewPool([]Exchanger{dead}, func() []Exchanger { return []Exchanger{fb} })
	if _, via, err = p.Exchange(context.Background(), q); err != nil || via != "isp" {
		t.Fatalf("fallback: via=%s err=%v", via, err)
	}
	if _, _, err = NewPool([]Exchanger{dead}, nil).Exchange(context.Background(), q); err == nil {
		t.Fatal("expected an error")
	}
}

func TestSafeSearch(t *testing.T) {
	s, addr, _ := setup(t, &fake{name: "f", zone: zone})
	p := *s.Policy()
	p.SafeSearch = true
	s.SetPolicy(&p, true)
	if got := ip(ask(t, addr, "www.google.ae.", dns.TypeA)); got != "216.239.38.120" {
		t.Errorf("google = %q", got)
	}
	for h, want := range map[string]bool{"google.com": true, "www.google.com.sa": true, "mail.google.com": false, "google.example.com": false, "notgoogle.com": false} {
		if (safeSearch(h) != "") != want {
			t.Errorf("safeSearch(%s) != %v", h, want)
		}
	}
}

func TestLocalNames(t *testing.T) {
	for h, want := range map[string]bool{"router": true, "nas.local": true, "1.1.168.192.in-addr.arpa": true, "5.0.20.172.in-addr.arpa": true, "5.0.40.172.in-addr.arpa": false, "8.8.8.8.in-addr.arpa": false, "site.com": false} {
		if isLocal(h) != want {
			t.Errorf("isLocal(%s) != %v", h, want)
		}
	}
}

func TestDoH(t *testing.T) {
	f := &fake{name: "f", zone: zone}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		q := new(dns.Msg)
		if q.Unpack(b) != nil || r.ProtoMajor != 2 {
			http.Error(w, "bad", 400)
			return
		}
		m, _ := f.Exchange(r.Context(), q)
		out, _ := m.Pack()
		w.Write(out)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	// The certificate is for example.com; the bootstrap IP is what makes it reachable.
	d, err := NewDoH("d", "https://example.com:"+port+"/dns-query", []string{"127.0.0.1"}, nil, roots)
	if err != nil {
		t.Fatal(err)
	}
	q := new(dns.Msg)
	q.SetQuestion("site.com.", dns.TypeA)
	r, err := d.Exchange(context.Background(), q)
	if err != nil || ip(r) != "93.184.216.34" || r.Id != q.Id {
		t.Fatalf("%v %v", r, err)
	}
	bad, _ := NewDoH("d", "https://evil.test:"+port+"/dns-query", []string{"127.0.0.1"}, nil, roots)
	if _, err := bad.Exchange(context.Background(), q); err == nil {
		t.Fatal("accepted a certificate for another host")
	}
}
