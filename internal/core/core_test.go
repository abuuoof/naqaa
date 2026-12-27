package core

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"testing"
	"testing/fstest"
	"time"

	"github.com/miekg/dns"

	"naqaa/internal/filter"
	"naqaa/internal/resolver"
)

type up struct{}

func (up) Name() string { return "up" }
func (up) Exchange(_ context.Context, q *dns.Msg) (*dns.Msg, error) {
	m := new(dns.Msg)
	m.SetReply(q)
	if q.Question[0].Qtype == dns.TypeA {
		rr, _ := dns.NewRR(q.Question[0].Name + " 60 IN A 93.184.216.34")
		m.Answer = []dns.RR{rr}
	}
	return m, nil
}

func start(t *testing.T, dir string) *App {
	t.Helper()
	a, err := Start(Options{DataDir: dir, DNS: []string{"127.0.0.1:0"}, HTTP: "127.0.0.1:0", Lists: embed.FS{}, Upstream: up{},
		UI: fstest.MapFS{"index.html": {Data: []byte("ui")}}, Version: "t"})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func do(t *testing.T, a *App, method, path, body string, head map[string]string) (int, map[string]any) {
	t.Helper()
	var rt Runtime
	readJSON(a.path("runtime.json"), &rt)
	r, _ := http.NewRequest(method, "http://"+rt.Addr+path, bytes.NewBufferString(body))
	for k, v := range head {
		if k == "Host" {
			r.Host = v
		}
		r.Header.Set(k, v)
	}
	resp, err := (&http.Client{Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var v map[string]any
	json.Unmarshal(b, &v)
	return resp.StatusCode, v
}

func TestAPIIsClosedToOthers(t *testing.T) {
	a := start(t, t.TempDir())
	defer a.Stop()
	ok := map[string]string{"X-Naqaa-Token": a.token, "X-Naqaa": "1"}
	for name, c := range map[string]struct {
		method, path string
		head         map[string]string
		want         int
	}{
		"no token":                {"GET", "/api/state", nil, 403},
		"wrong token":             {"GET", "/api/state", map[string]string{"X-Naqaa-Token": "x"}, 403},
		"token":                   {"GET", "/api/state", ok, 200},
		"cookie, cross-site post": {"POST", "/api/flush", map[string]string{"Cookie": "naqaa=" + a.token}, 403},
		"DNS rebinding":           {"GET", "/api/state", map[string]string{"X-Naqaa-Token": a.token, "Host": "evil.test"}, 403},
		"web page heartbeat":      {"GET", "/ext/hello", map[string]string{"Origin": "https://evil.test"}, 403},
		"extension heartbeat":     {"GET", "/ext/hello?v=1", map[string]string{"Origin": "chrome-extension://abc"}, 200},
		"login":                   {"GET", "/?k=" + a.token, nil, 303},
	} {
		if got, _ := do(t, a, c.method, c.path, "{}", c.head); got != c.want {
			t.Errorf("%s: %d want %d", name, got, c.want)
		}
	}
}

func TestRulesPauseAndPersistence(t *testing.T) {
	dir := t.TempDir()
	a := start(t, dir)
	h := map[string]string{"X-Naqaa-Token": a.token, "X-Naqaa": "1"}
	blocked := func(host string) bool {
		q := new(dns.Msg)
		q.SetQuestion(host+".", dns.TypeA)
		r := a.dns.Resolve(context.Background(), q)
		return len(r.Answer) == 1 && r.Answer[0].(*dns.A).A.IsUnspecified()
	}
	post := func(path, body string, want int) {
		t.Helper()
		if got, v := do(t, a, "POST", path, body, h); got != want {
			t.Errorf("%s %s: %d %v", path, body, got, v)
		}
	}
	post("/api/rule", `{"domain":"https://Ads.Example.com/x?y","action":"block"}`, 200)
	post("/api/rule", `{"domain":"no spaces allowed","action":"block"}`, 400)
	post("/api/rule", `{"domain":"1.2.3.4","action":"block"}`, 400)
	post("/api/config", `{"services":{"tiktok":true,"../x":true}}`, 200)
	post("/api/config", `{"upstreams":[]}`, 400)
	post("/api/config", `{"customDns":"127.0.0.1","upstreams":["custom"]}`, 400)
	post("/api/custom", `{"url":"http://plain.test/list"}`, 400)
	if !blocked("ads.example.com") || !blocked("www.tiktok.com") || blocked("example.com") {
		t.Error("rules not applied")
	}
	post("/api/pause", `{"minutes":5}`, 200)
	if blocked("ads.example.com") {
		t.Error("pause ignored")
	}
	post("/api/protection", `{"on":true}`, 200)
	if !blocked("ads.example.com") {
		t.Error("resume ignored")
	}
	_, exported := do(t, a, "GET", "/api/export", "", h)
	a.Stop()

	b := start(t, dir)
	defer b.Stop()
	if c := b.config(); !c.Rules["ads.example.com"] || !c.Services["tiktok"] || c.Services["../x"] {
		t.Errorf("not persisted: %+v", c)
	}
	if b.token != a.token {
		t.Error("an open window would be logged out by a restart")
	}
	exported["custom"] = []any{map[string]any{"id": "../../evil", "name": "x", "url": "https://x.test/l"}}
	body, _ := json.Marshal(exported)
	if got, v := do(t, b, "POST", "/api/import", string(body), h); got != 200 {
		t.Fatalf("import: %d %v", got, v)
	}
	if id := b.config().Custom[0].ID; id != customID("https://x.test/l") {
		t.Errorf("imported ID kept: %q", id)
	}
}

func TestEmbeddedTestHostsAreBlocked(t *testing.T) {
	// The in-app test must reflect the shipped lists.
	var ls []*filter.List
	for _, id := range []string{"ads", "adguard", "popups", "threats", "windows"} {
		l, err := openAsset(id)
		if err != nil {
			t.Skip(err)
		}
		ls = append(ls, l)
	}
	e := filter.Build(ls, nil)
	for _, g := range adHosts {
		for _, h := range g.hosts {
			if !e.Check(h).Blocked {
				t.Errorf("%s is not blocked by the default lists", h)
			}
		}
	}
}

func TestReport(t *testing.T) {
	s := newStats(t.TempDir(), true)
	now := time.Date(2026, 1, 2, 0, 30, 0, 0, time.Local)
	for i := 0; i < 3; i++ {
		s.add(resolver.Event{Time: now.Add(-time.Hour), Host: "ad.test", Status: "blocked", Source: "ads"})
	}
	s.add(resolver.Event{Time: now, Host: "ok.test", Status: "ok"})
	r := s.report(1, now)
	if len(r.Points) != 24 || r.Total != 4 || r.Blocked != 3 || r.Top[0].Count != 3 || r.Points[22].Blocked != 3 {
		t.Errorf("%+v", r)
	}
	if ev, seq := s.since(2, 10); len(ev) != 2 || seq != 4 {
		t.Errorf("since: %v %d", ev, seq)
	}
}

func TestIsBlockedAnswer(t *testing.T) {
	zero, real := []net.IP{net.IPv4zero}, []net.IP{net.IPv4(1, 2, 3, 4)}
	noData := &net.DNSError{Err: "no data"} // what Windows makes of 0.0.0.0
	for _, c := range []struct {
		name string
		ips  []net.IP
		err  error
		ours bool
		want bool
	}{
		{"zero address", zero, nil, true, true},
		{"real address", real, nil, true, false},
		{"no address, our rule", nil, noData, true, true},
		{"no address, not our rule", nil, noData, false, false},
		{"timeout", nil, &net.DNSError{Err: "timeout", IsTimeout: true}, true, false},
	} {
		if got := isBlockedAnswer(c.ips, c.err, c.ours); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestHours(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.Local) }
	night, day := Hours{true, 21 * 60, 7 * 60}, Hours{true, 9 * 60, 17 * 60}
	for _, c := range []struct {
		h    Hours
		t    time.Time
		want bool
	}{
		{night, at(23, 0), true}, {night, at(6, 59), true}, {night, at(7, 0), false}, {night, at(20, 59), false}, {night, at(21, 0), true},
		{day, at(9, 0), true}, {day, at(17, 0), false}, {day, at(3, 0), false}, {Hours{false, 540, 600}, at(3, 0), true}, {Hours{}, at(3, 0), true},
	} {
		if c.h.lock(c.t) != c.want {
			t.Errorf("%+v at %s", c.h, c.t.Format("15:04"))
		}
	}
}

func TestServicesFollowHours(t *testing.T) {
	a := start(t, t.TempDir())
	defer a.Stop()
	blocked := func() bool { return a.blocks("tiktok.com") }
	now := time.Now()
	m := now.Hour()*60 + now.Minute()
	a.change(func(c *Config) error {
		c.Services["tiktok"] = true
		c.Hours = Hours{true, (m + 1380) % 1440, (m + 60) % 1440}
		return nil
	})
	a.rebuild()
	if !blocked() {
		t.Error("open during the locked hours")
	}
	a.change(func(c *Config) error { c.Hours = Hours{true, (m + 120) % 1440, (m + 180) % 1440}; return nil })
	a.followHours() // the minute the lock ends
	if blocked() {
		t.Error("still locked outside the hours")
	}
}
