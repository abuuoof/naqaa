package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"

	"naqaa/internal/netcfg"
	"naqaa/internal/resolver"
)

// job is one running or finished measurement. The window polls it.
type job struct {
	mu     sync.Mutex
	done   bool
	err    string
	data   any
	cancel context.CancelFunc
}

func (j *job) set(v any) {
	j.mu.Lock()
	j.data = v
	j.mu.Unlock()
}

func (j *job) view() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	return map[string]any{"done": j.done, "error": j.err, "data": j.data}
}

type jobs struct {
	mu sync.Mutex
	m  map[string]*job
}

func (a *App) startJob(kind string, params json.RawMessage) error {
	run, ok := map[string]func(context.Context, *job, json.RawMessage) error{
		"ping": a.jobPing, "dns": a.jobDNS, "speed": a.jobSpeed, "ads": a.jobAds, "diag": a.jobDiag,
	}[kind]
	if !ok {
		return errors.New("unknown test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	j := &job{cancel: cancel}
	a.jobs.mu.Lock()
	if a.jobs.m == nil {
		a.jobs.m = map[string]*job{}
	}
	if old := a.jobs.m[kind]; old != nil {
		old.cancel()
	}
	a.jobs.m[kind] = j
	a.jobs.mu.Unlock()
	go func() {
		defer cancel()
		err := run(ctx, j, params)
		j.mu.Lock()
		j.done = true
		if err != nil {
			j.err = shorten(err)
		}
		j.mu.Unlock()
	}()
	return nil
}

func (a *App) job(kind string) *job {
	a.jobs.mu.Lock()
	defer a.jobs.mu.Unlock()
	return a.jobs.m[kind]
}

// ---- ping

type target struct {
	Group string `json:"group"`
	Name  string `json:"name"`
	Host  string `json:"host"`
	tcp   bool   // the server ignores ICMP, so time a TCP handshake
}

var pingTargets = []target{
	{"الإنترنت", "Cloudflare", "1.1.1.1", false},
	{"الإنترنت", "Google", "8.8.8.8", false},
	{"خوادم الألعاب حسب المنطقة", "الإمارات", "dynamodb.me-central-1.amazonaws.com", true},
	{"خوادم الألعاب حسب المنطقة", "البحرين", "dynamodb.me-south-1.amazonaws.com", true},
	{"خوادم الألعاب حسب المنطقة", "الهند (مومباي)", "dynamodb.ap-south-1.amazonaws.com", true},
	{"خوادم الألعاب حسب المنطقة", "ألمانيا (فرانكفورت)", "dynamodb.eu-central-1.amazonaws.com", true},
	{"خوادم الألعاب حسب المنطقة", "سنغافورة", "dynamodb.ap-southeast-1.amazonaws.com", true},
	{"خوادم الألعاب حسب المنطقة", "أمريكا (فرجينيا)", "dynamodb.us-east-1.amazonaws.com", true},
	{"المواقع", "يوتيوب", "www.youtube.com", true},
	{"المواقع", "إنستغرام", "www.instagram.com", true},
	{"المواقع", "ستيم", "store.steampowered.com", true},
}

type pingResult struct {
	target
	Method  string    `json:"method"`
	Samples []float64 `json:"samples"` // -1 is a lost packet
	Median  float64   `json:"median"`
	Min     float64   `json:"min"`
	Max     float64   `json:"max"`
	Jitter  float64   `json:"jitter"`
	Loss    float64   `json:"loss"`
	Error   string    `json:"error"`
}

func (r *pingResult) summarise() {
	var ok []float64
	jit, n := 0.0, 0
	prev := -1.0
	for _, s := range r.Samples {
		if s < 0 {
			prev = -1
			continue
		}
		if prev >= 0 {
			jit += math.Abs(s - prev)
			n++
		}
		prev = s
		ok = append(ok, s)
	}
	if len(r.Samples) > 0 {
		r.Loss = 100 * float64(len(r.Samples)-len(ok)) / float64(len(r.Samples))
	}
	if n > 0 {
		r.Jitter = jit / float64(n)
	}
	r.Median = median(ok)
	if len(ok) > 0 {
		s := append([]float64(nil), ok...)
		sort.Float64s(s)
		r.Min, r.Max = s[0], s[len(s)-1]
	}
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return -1
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	if n := len(s); n%2 == 0 {
		return (s[n/2-1] + s[n/2]) / 2
	}
	return s[len(s)/2]
}

func tcpPing(ip string, timeout time.Duration) (float64, error) {
	t := time.Now()
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, "443"), timeout)
	if err != nil {
		return 0, err
	}
	d := time.Since(t)
	c.Close()
	return float64(d.Microseconds()) / 1000, nil
}

// hostOnly accepts a hostname, IP or pasted link.
func hostOnly(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	s, _, _ = strings.Cut(s, "/")
	s, _, _ = strings.Cut(s, "?")
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		s = s[i+1:]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	return strings.Trim(s, ".[]")
}

func (a *App) jobPing(ctx context.Context, j *job, params json.RawMessage) error {
	var p struct {
		Host  string `json:"host"`
		Count int    `json:"count"`
	}
	json.Unmarshal(params, &p)
	targets := pingTargets
	if p.Host != "" {
		targets = []target{{"مخصص", hostOnly(p.Host), hostOnly(p.Host), false}}
	}
	n := 10
	if p.Count > 0 {
		n = min(p.Count, 200)
	}
	res := make([]pingResult, len(targets))
	var mu sync.Mutex
	publish := func() {
		out := make([]pingResult, len(res))
		copy(out, res)
		j.set(out)
	}
	var wg sync.WaitGroup
	for i, t := range targets {
		res[i] = pingResult{target: t, Method: "ICMP", Samples: []float64{}, Median: -1}
		wg.Add(1)
		go func() {
			defer wg.Done()
			ips, err := a.dns.LookupIPs(ctx, t.Host)
			if err != nil {
				mu.Lock()
				res[i].Error = "تعذّر العثور على العنوان"
				publish()
				mu.Unlock()
				return
			}
			fn := netcfg.Ping
			tcp := t.tcp
			if !tcp && p.Host != "" { // many sites drop ICMP; find out once
				if _, err := netcfg.Ping(ips[0], 1500*time.Millisecond); err != nil {
					tcp = true
				}
			}
			if tcp {
				fn = tcpPing
			}
			for k := 0; k < n && ctx.Err() == nil; k++ {
				ms, err := fn(ips[0], 2*time.Second)
				if err != nil {
					ms = -1
				}
				mu.Lock()
				r := &res[i]
				if tcp {
					r.Method = "TCP"
				}
				r.Samples = append(append([]float64{}, r.Samples...), ms)
				r.summarise()
				publish()
				mu.Unlock()
				select {
				case <-time.After(250 * time.Millisecond):
				case <-ctx.Done():
				}
			}
		}()
	}
	wg.Wait()
	return nil
}

// ---- DNS comparison

type dnsResult struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Server string  `json:"server"`
	Plain  float64 `json:"plain"` // median ms, -1 when unreachable
	DoH    float64 `json:"doh"`
	Failed int     `json:"failed"`
	Done   bool    `json:"done"`
}

var benchNames = []string{"www.google.com", "www.youtube.com", "www.instagram.com", "www.whatsapp.com", "www.netflix.com", "store.steampowered.com", "www.amazon.ae", "www.wikipedia.org"}

func (a *App) jobDNS(ctx context.Context, j *job, _ json.RawMessage) error {
	var res []dnsResult
	var clients [][2]resolver.Exchanger
	for _, x := range a.localServers() {
		res = append(res, dnsResult{ID: "auto", Name: "DNS شركة الاتصالات", Server: "تلقائي من الراوتر", Plain: -1, DoH: -1})
		clients = append(clients, [2]resolver.Exchanger{x, nil})
		break
	}
	for _, p := range resolver.Providers {
		r := dnsResult{ID: p.ID, Name: p.Name, Plain: -1, DoH: -1}
		var c [2]resolver.Exchanger
		if len(p.Plain) > 0 {
			r.Server = p.Plain[0]
			c[0] = resolver.NewPlain(p.Name, p.Plain[0])
		} else {
			r.Server = p.DoHIPs[0]
		}
		c[1], _ = resolver.NewDoH(p.Name, p.DoH, p.DoHIPs, nil, nil)
		res, clients = append(res, r), append(clients, c)
	}
	publish := func() { j.set(append([]dnsResult(nil), res...)) }
	publish()
	// One provider at a time: parallel queries would disturb each other's timing.
	for i, c := range clients {
		for k, x := range c {
			if x == nil {
				continue
			}
			var ms []float64
			fails := 0
			for q, name := range append([]string{"example.com"}, benchNames...) {
				if ctx.Err() != nil {
					return errors.New("انتهى وقت الاختبار")
				}
				if fails >= 2 && len(ms) == 0 {
					break
				}
				m := new(dns.Msg)
				m.SetQuestion(dns.Fqdn(name), dns.TypeA)
				m.SetEdns0(1232, false)
				cx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
				t := time.Now()
				_, err := x.Exchange(cx, m)
				cancel()
				if err != nil {
					fails++
					continue
				}
				if q > 0 { // the first query pays for opening the connection
					ms = append(ms, float64(time.Since(t).Microseconds())/1000)
				}
			}
			if k == 0 {
				res[i].Plain = median(ms)
			} else {
				res[i].DoH = median(ms)
			}
			res[i].Failed += fails
			publish()
		}
		res[i].Done = true
		publish()
	}
	return nil
}

// ---- speed

type speedResult struct {
	Phase  string    `json:"phase"` // ping, down, up, done
	Server string    `json:"server"`
	Idle   float64   `json:"idle"`
	Loaded float64   `json:"loaded"` // latency while the line is busy
	Down   float64   `json:"down"`   // Mbit/s
	Up     float64   `json:"up"`
	Series []float64 `json:"series"`
}

type speedServer struct{ name, host, down, up string }

// Cloudflare refuses programs on some lines (403, a check meant for browsers).
// Then the servers of Apple's own network test measure instead.
var speedServers = []speedServer{
	{"Cloudflare", "https://speed.cloudflare.com", "/__down?bytes=25000000", "/__up"},
	{"Apple", "https://mensura.cdn-apple.com", "/api/v1/gm/large", "/api/v1/gm/slurp"},
}

var speedDown, speedUp = 9 * time.Second, 8 * time.Second

type zeros struct {
	left int64
	n    *atomic.Int64
	ctx  context.Context
}

func (z *zeros) Read(p []byte) (int, error) {
	if z.left <= 0 {
		return 0, io.EOF
	}
	if err := z.ctx.Err(); err != nil {
		return 0, err
	}
	n := int(min(int64(len(p)), z.left, 32<<10))
	clear(p[:n])
	z.left -= int64(n)
	z.n.Add(int64(n))
	return n, nil
}

func (a *App) jobSpeed(ctx context.Context, j *job, _ json.RawMessage) error {
	r := speedResult{Phase: "ping", Idle: -1, Loaded: -1, Series: []float64{}}
	publish := func() { c := r; c.Series = append([]float64{}, r.Series...); j.set(c) }
	publish()
	var idle []float64
	for i := 0; i < 8; i++ {
		if ms, err := tcpPing("1.1.1.1", time.Second); err == nil {
			idle = append(idle, ms)
		}
	}
	r.Idle = median(idle)

	phase := func(name string, most time.Duration, work func(context.Context, *atomic.Int64) error) (float64, error) {
		r.Phase, r.Series = name, nil
		publish()
		cx, cancel := context.WithTimeout(ctx, most)
		defer cancel()
		var total atomic.Int64
		var wg sync.WaitGroup
		errs := make(chan error, 6)
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for cx.Err() == nil {
					if err := work(cx, &total); err != nil {
						if cx.Err() == nil {
							errs <- err
						}
						return
					}
				}
			}()
		}
		stopped := make(chan struct{})
		go func() { wg.Wait(); close(stopped) }()
		var loaded, rates []float64
		last, at := int64(0), time.Now()
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for run := true; run; {
			select {
			case <-stopped:
				if cx.Err() == nil { // every worker gave up; what was sent until then says nothing
					return 0, <-errs
				}
				run = false
			case <-tick.C:
				now, t := total.Load(), time.Now()
				rate := float64(now-last) * 8 / t.Sub(at).Seconds() / 1e6
				last, at = now, t
				rates = append(rates, rate)
				r.Series = append(r.Series, rate)
				publish()
				if len(rates)%4 == 0 && name == "down" {
					if ms, err := tcpPing("1.1.1.1", time.Second); err == nil {
						loaded = append(loaded, ms)
					}
					last, at = total.Load(), time.Now()
				}
			}
		}
		if name == "down" {
			r.Loaded = median(loaded)
		}
		if total.Load() == 0 {
			select {
			case err := <-errs:
				return 0, err
			default:
				return 0, errors.New("ما وصلت أي بيانات من خادم القياس")
			}
		}
		// Skip the ramp-up, then drop the slowest third: this is close to what
		// the line sustains.
		if len(rates) > 8 {
			rates = rates[6:]
		}
		sort.Float64s(rates)
		rates = rates[len(rates)/3:]
		s := 0.0
		for _, x := range rates {
			s += x
		}
		return s / float64(len(rates)), nil
	}

	// measure uses the first server that serves this line, and stays with it.
	servers := speedServers
	measure := func(name string, most time.Duration, work func(context.Context, speedServer, *atomic.Int64) error) (float64, error) {
		for {
			s := servers[0]
			r.Server = s.name
			v, err := phase(name, most, func(cx context.Context, n *atomic.Int64) error { return work(cx, s, n) })
			if err == nil || len(servers) == 1 || ctx.Err() != nil {
				return v, err
			}
			log.Printf("speed: %s: %v", s.host, err)
			servers = servers[1:]
		}
	}
	send := func(req *http.Request) (*http.Response, error) {
		req.Header.Set("User-Agent", "Naqaa/"+a.opt.Version)
		resp, err := a.client.Do(req)
		if err == nil && resp.StatusCode != 200 {
			resp.Body.Close()
			return nil, fmt.Errorf("خادم القياس رفض الطلب (%d). جرّب بعد شوي", resp.StatusCode)
		}
		return resp, err
	}

	var err error
	r.Down, err = measure("down", speedDown, func(cx context.Context, s speedServer, n *atomic.Int64) error {
		req, _ := http.NewRequestWithContext(cx, "GET", s.host+s.down, nil)
		resp, err := send(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		buf := make([]byte, 64<<10)
		for {
			k, err := resp.Body.Read(buf)
			n.Add(int64(k))
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	})
	if err != nil {
		return err
	}
	r.Up, err = measure("up", speedUp, func(cx context.Context, s speedServer, n *atomic.Int64) error {
		const size = 5_000_000
		req, _ := http.NewRequestWithContext(cx, "POST", s.host+s.up, &zeros{size, n, cx})
		req.ContentLength = size
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, err := send(req)
		if err != nil {
			return err
		}
		return resp.Body.Close()
	})
	r.Phase = "done"
	publish()
	return err
}

// ---- ad blocking test

type adHost struct {
	Group   string `json:"group"`
	Host    string `json:"host"`
	Blocked bool   `json:"blocked"`
	Done    bool   `json:"done"`
}

var adHosts = []struct {
	group string
	hosts []string
}{
	{"إعلانات جوجل", []string{"pagead2.googlesyndication.com", "securepubads.g.doubleclick.net", "adservice.google.com", "googleads.g.doubleclick.net", "tpc.googlesyndication.com", "static.doubleclick.net"}},
	{"شبكات إعلانات", []string{"ib.adnxs.com", "static.criteo.net", "trc.taboola.com", "widgets.outbrain.com", "aax.amazon-adsystem.com", "ads.pubmatic.com", "fastlane.rubiconproject.com", "cdn.adsafeprotected.com", "media.net", "adcolony.com"}},
	{"نوافذ منبثقة", []string{"propellerads.com", "popads.net", "popcash.net", "exoclick.com", "onclickads.net"}},
	{"إعلانات التطبيقات والألعاب", []string{"unityads.unity3d.com", "ads.mopub.com", "applovin.com", "ms.applovin.com", "init.supersonicads.com", "vungle.com", "ads.inmobi.com", "app.chartboost.com"}},
	{"متتبعات", []string{"www.google-analytics.com", "ssl.google-analytics.com", "script.hotjar.com", "mc.yandex.ru", "cdn.mxpnl.com", "sb.scorecardresearch.com", "pixel.quantserve.com", "bat.bing.com", "api.segment.io", "cdn.branch.io"}},
	{"وسائل التواصل", []string{"ads.tiktok.com", "analytics.tiktok.com", "ads-api.twitter.com", "pixel.facebook.com", "an.facebook.com", "ads.linkedin.com", "tr.snapchat.com", "events.reddit.com"}},
	{"ويندوز وأوفيس", []string{"vortex.data.microsoft.com", "watson.telemetry.microsoft.com", "ads.msn.com", "telemetry.microsoft.com"}},
}

// systemLookup resolves the way every program on the computer does.
func (a *App) systemLookup(ctx context.Context, host string) ([]net.IP, error) {
	r := net.DefaultResolver
	if !a.opt.ManageOS {
		a.mu.Lock()
		bound := a.bound
		a.mu.Unlock()
		r = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			if len(bound) == 0 {
				return nil, errors.New("DNS server is not running")
			}
			return (&net.Dialer{}).DialContext(ctx, network, bound[0])
		}}
	}
	return r.LookupIP(ctx, "ip4", host)
}

// isBlockedAnswer reads the outcome of a system lookup. Windows does not hand
// 0.0.0.0 to programs: it reports that the name has no address. That counts as
// a block only when our own rules block the name.
func isBlockedAnswer(ips []net.IP, err error, ours bool) bool {
	for _, ip := range ips {
		if !ip.IsUnspecified() {
			return false
		}
	}
	if len(ips) > 0 {
		return true
	}
	var ne net.Error
	if err == nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.As(err, &ne) && ne.Timeout() {
		return false
	}
	return ours
}

func (a *App) blocks(host string) bool {
	return !a.isPaused() && a.config().Enabled && a.dns.Policy().Engine.Check(host).Blocked
}

func (a *App) jobAds(ctx context.Context, j *job, _ json.RawMessage) error {
	var res []adHost
	for _, g := range adHosts {
		for _, h := range g.hosts {
			res = append(res, adHost{Group: g.group, Host: h})
		}
	}
	publish := func() { j.set(append([]adHost(nil), res...)) }
	publish()
	// Without a working line, "not reachable" would look like "blocked".
	if _, err := a.systemLookup(ctx, "www.google.com"); err != nil {
		return errors.New("ما فيه اتصال بالإنترنت، شغّل الاتصال وأعد الاختبار")
	}
	for i := range res {
		cx, cancel := context.WithTimeout(ctx, 4*time.Second)
		ips, err := a.systemLookup(cx, res[i].Host)
		cancel()
		res[i].Blocked, res[i].Done = isBlockedAnswer(ips, err, a.blocks(res[i].Host)), true
		publish()
		if ctx.Err() != nil {
			return errors.New("انتهى وقت الاختبار")
		}
	}
	return nil
}

// ---- diagnosis

type step struct {
	Title  string `json:"title"`
	Status string `json:"status"` // ok, warn, fail
	Detail string `json:"detail"`
}

func (a *App) jobDiag(ctx context.Context, j *job, _ json.RawMessage) error {
	var steps []step
	add := func(title, status, detail string) {
		steps = append(steps, step{title, status, detail})
		j.set(append([]step(nil), steps...))
	}
	a.mu.Lock()
	ads, netErr, rules, bound := a.adapters, a.netErr, a.rules, a.bound
	a.mu.Unlock()
	c := a.config()

	if len(ads) == 0 && a.opt.ManageOS {
		add("كرت الشبكة", "fail", "ما فيه شبكة متصلة. تأكد من الواي فاي أو الكيبل.")
	}
	for _, ad := range ads {
		add("كرت الشبكة", "ok", ad.Name+"، سرعة الوصلة "+fmt.Sprint(ad.Mbps)+" ميجابت")
		if len(ad.Gateways) > 0 {
			ms, err := netcfg.Ping(ad.Gateways[0], 2*time.Second)
			switch {
			case err != nil:
				add("الراوتر", "warn", "ما رد على البنق. بعض الراوترات تقفله، ولا يعني أن فيه مشكلة.")
			case ms > 20:
				add("الراوتر", "warn", fmt.Sprintf("بطيء: %.0f مللي ثانية. قرّب من الراوتر أو استخدم كيبل.", ms))
			default:
				add("الراوتر", "ok", fmt.Sprintf("يرد خلال %.1f مللي ثانية", ms))
			}
		}
	}
	if ms, err := tcpPing("1.1.1.1", 3*time.Second); err == nil {
		add("الإنترنت", "ok", fmt.Sprintf("متصل، %.0f مللي ثانية", ms))
	} else if ms, err := tcpPing("8.8.8.8", 3*time.Second); err == nil {
		add("الإنترنت", "ok", fmt.Sprintf("متصل، %.0f مللي ثانية", ms))
	} else {
		add("الإنترنت", "fail", "ما فيه اتصال بالخارج. أعد تشغيل الراوتر أو كلّم شركة الاتصالات.")
	}

	q := new(dns.Msg)
	q.SetQuestion(fmt.Sprintf("naqaa-%d.example.com.", time.Now().UnixNano()), dns.TypeA)
	t := time.Now()
	_, via, err := a.dns.Policy().Pool.Exchange(ctx, q)
	switch {
	case err != nil:
		add("خادم DNS", "fail", "ما قدرنا نوصل لأي خادم DNS.")
	case via == "DNS الشبكة":
		add("خادم DNS", "warn", "الخوادم المشفّرة ما ترد على شبكتك، فنستخدم DNS شركة الاتصالات. الحجب شغّال.")
	default:
		add("خادم DNS", "ok", fmt.Sprintf("%s رد خلال %d مللي ثانية", via, time.Since(t).Milliseconds()))
	}

	if err := a.selfTest(); err != nil {
		add("محرك الحجب", "fail", "منفذ DNS مشغول أو المحرك متوقف. أعد تشغيل الجهاز.")
	} else {
		add("محرك الحجب", "ok", fmt.Sprintf("يعمل على %s", strings.Join(bound, " و ")))
	}
	if rules == 0 {
		add("قوائم الحجب", "fail", "ما فيه أي قائمة مفعّلة.")
	} else {
		add("قوائم الحجب", "ok", fmt.Sprintf("%d قاعدة محمّلة", rules))
	}
	switch {
	case !c.Enabled:
		add("توجيه الجهاز", "warn", "الحماية مطفأة من الصفحة الرئيسية.")
	case netErr != "":
		add("توجيه الجهاز", "fail", netErr)
	default:
		const ad = "pagead2.googlesyndication.com"
		ips, err := a.systemLookup(ctx, ad)
		if isBlockedAnswer(ips, err, a.blocks(ad)) {
			add("توجيه الجهاز", "ok", "برامج جهازك تمر على نقاء، وجرّبنا نطاق إعلاني وانحجب.")
		} else if a.isPaused() {
			add("توجيه الجهاز", "warn", "الحجب متوقف مؤقتًا.")
		} else {
			add("توجيه الجهاز", "fail", "نطاق إعلاني قدر يمر. إذا عندك VPN شغّال فهو يستخدم DNS خاص فيه.")
		}
	}
	for _, b := range browsersWithOwnDNS() {
		add("متصفح "+b, "warn", "مضبوط على DNS خاص فيه ويتجاوز نقاء. من إعدادات المتصفح ابحث عن DNS الآمن واختر مزوّد الخدمة الحالي.")
	}
	return nil
}

// browsersWithOwnDNS reads the public settings file of Chromium browsers to
// spot a manually chosen secure DNS provider.
func browsersWithOwnDNS() []string {
	var out []string
	for _, dir := range netcfg.UserDirs() {
		for _, b := range [][2]string{{"كروم", `Google\Chrome`}, {"إيدج", `Microsoft\Edge`}, {"بريف", `BraveSoftware\Brave-Browser`}} {
			raw, err := os.ReadFile(filepath.Join(dir, b[1], "User Data", "Local State"))
			if err != nil {
				continue
			}
			var s struct {
				DoH struct {
					Mode string `json:"mode"`
				} `json:"dns_over_https"`
			}
			if json.Unmarshal(raw, &s) == nil && s.DoH.Mode == "secure" {
				out = append(out, b[0])
			}
		}
	}
	return out
}
