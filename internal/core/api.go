package core

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path"
	"runtime"
	"slices"
	"strings"
	"time"

	"naqaa/internal/filter"
	"naqaa/internal/netcfg"
	"naqaa/internal/resolver"
)

const cookieName = "naqaa"

func (a *App) serveHTTP() error {
	ln, err := net.Listen("tcp", a.opt.HTTP)
	if err != nil { // the usual port is taken: any free one will do
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return err
		}
	}
	addr := ln.Addr().String()
	if err := writeJSON(a.path("runtime.json"), Runtime{addr, a.token, a.opt.Version}); err != nil {
		return err
	}
	mux := http.NewServeMux()
	files := http.FileServerFS(a.opt.UI)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if k := r.URL.Query().Get("k"); k != "" && a.valid(k) {
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: a.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		files.ServeHTTP(w, r)
	})
	mux.Handle("GET /", files)
	mux.HandleFunc("GET /ext/hello", a.hello)
	get := func(path string, f func(*http.Request) (any, error)) { mux.HandleFunc("GET /api/"+path, a.guard(f)) }
	post := func(path string, f func(*http.Request) (any, error)) { mux.HandleFunc("POST /api/"+path, a.guard(f)) }

	get("live", a.apiLive)
	get("state", func(*http.Request) (any, error) { return a.state(), nil })
	get("stats", func(r *http.Request) (any, error) {
		days := 1
		fmt.Sscan(r.URL.Query().Get("days"), &days)
		ago := 0 // the same period, that many days earlier
		fmt.Sscan(r.URL.Query().Get("ago"), &ago)
		return a.stats.report(min(max(days, 1), 30), time.Now().AddDate(0, 0, -min(max(ago, 0), 30))), nil
	})
	get("notes", func(*http.Request) (any, error) { return a.notes(), nil })
	get("job", func(r *http.Request) (any, error) {
		j := a.job(r.URL.Query().Get("kind"))
		if j == nil {
			return map[string]any{"done": true, "data": nil}, nil
		}
		return j.view(), nil
	})
	get("connections", func(*http.Request) (any, error) { return a.connections() })
	get("export", func(*http.Request) (any, error) { return a.public(), nil })
	get("check", a.apiCheck)
	get("private", a.apiPrivate)
	get("vpn", func(*http.Request) (any, error) { return a.vpn.Snapshot(), nil })
	post("vpn-next", func(*http.Request) (any, error) { a.vpn.Next(); return a.vpn.Snapshot(), nil })

	own := func(path string, f func(*http.Request) (any, error)) { post(path, a.owner(f)) }
	post("job", func(r *http.Request) (any, error) {
		var p struct {
			Kind   string          `json:"kind"`
			Params json.RawMessage `json:"params"`
			Stop   bool            `json:"stop"`
		}
		if err := body(r, &p); err != nil {
			return nil, err
		}
		if p.Stop {
			if j := a.job(p.Kind); j != nil {
				j.cancel()
			}
			return nil, nil
		}
		return nil, a.startJob(p.Kind, p.Params)
	})
	own("protection", func(r *http.Request) (any, error) {
		var p struct{ On bool }
		if err := body(r, &p); err != nil {
			return nil, err
		}
		a.mu.Lock()
		a.paused = time.Time{}
		a.mu.Unlock()
		if err := a.change(func(c *Config) error { c.Enabled = p.On; return nil }); err != nil {
			return nil, err
		}
		a.applyNetwork()
		a.refresh()
		return a.state(), nil
	})
	own("pause", func(r *http.Request) (any, error) {
		var p struct{ Minutes int }
		if err := body(r, &p); err != nil {
			return nil, err
		}
		if p.Minutes < 0 || p.Minutes > 24*60 {
			return nil, errors.New("مدة غير صالحة")
		}
		a.mu.Lock()
		a.paused = time.Now().Add(time.Duration(p.Minutes) * time.Minute)
		a.mu.Unlock()
		a.refresh()
		return a.state(), nil
	})
	own("config", a.apiConfig)
	own("rule", a.apiRule)
	own("custom", a.apiCustom)
	post("update", func(*http.Request) (any, error) { return nil, a.updateLists(true) })
	post("upgrade", func(r *http.Request) (any, error) {
		var p struct{ Install bool }
		if err := body(r, &p); err != nil {
			return nil, err
		}
		if err := a.upgrade(true, p.Install); err != nil {
			return nil, errors.New("تعذّر التحديث: " + shorten(err))
		}
		if !p.Install {
			go a.upgrade(false, false) // fetch it in the background
		}
		return a.state(), nil
	})
	post("unlock", a.apiUnlock)
	post("lock", func(*http.Request) (any, error) {
		a.mu.Lock()
		a.openUntil = time.Time{}
		a.mu.Unlock()
		return a.state(), nil
	})
	own("pin", a.apiPIN)
	own("vpn", func(r *http.Request) (any, error) {
		var p struct {
			On      *bool
			Minutes *int
			Remove  string
			Name    string
			Text    string
		}
		err := body(r, &p)
		switch {
		case err != nil:
		case p.On != nil:
			err = a.vpn.Switch(*p.On)
		case p.Minutes != nil:
			err = a.vpn.SetMinutes(*p.Minutes)
		case p.Remove != "":
			err = a.vpn.Remove(p.Remove)
		default:
			err = a.vpn.Add(p.Name, p.Text)
		}
		return a.vpn.Snapshot(), err
	})
	a.phoneRoutes(get, own)
	own("reset", func(*http.Request) (any, error) {
		if err := a.change(func(c *Config) error {
			n := defaults()
			n.Apps, n.PIN, n.Phones = c.Apps, c.PIN, c.Phones
			*c = n
			return nil
		}); err != nil {
			return nil, err
		}
		a.stats.setKeep(true)
		a.rebuild()
		a.applyNetwork()
		a.refresh()
		return a.state(), nil
	})
	post("flush", func(*http.Request) (any, error) { a.refresh(); return nil, nil })
	post("repair", func(*http.Request) (any, error) {
		a.dns.Flush()
		a.netMu.Lock()
		a.tries = map[string]attempt{}
		a.netMu.Unlock()
		a.applyNetwork()
		a.refresh()
		return a.state(), nil
	})
	own("clear", func(*http.Request) (any, error) { a.stats.clear(); return nil, nil })
	own("app", a.apiApp)
	own("import", func(r *http.Request) (any, error) {
		var n Config
		if err := body(r, &n); err != nil {
			return nil, errors.New("الملف ما هو ملف إعدادات نقاء")
		}
		if n.Lists == nil || n.Upstreams == nil {
			return nil, errors.New("الملف ما هو ملف إعدادات نقاء")
		}
		n.fill()
		if err := a.change(func(c *Config) error {
			n.PIN = c.PIN
			n.Apps = c.Apps     // firewall rules belong to this computer
			n.Phones = c.Phones // and so does the link to the phones
			if err := validate(&n); err != nil {
				return err
			}
			*c = n
			return nil
		}); err != nil {
			return nil, err
		}
		a.stats.setKeep(n.KeepLog)
		a.rebuild()
		a.applyNetwork()
		go a.updateLists(false)
		return a.state(), nil
	})

	host := addr
	_, port, _ := net.SplitHostPort(addr)
	a.web = &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A web page must not reach us through a name it controls (DNS rebinding).
		if r.Host != host && r.Host != "localhost:"+port {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache")
		mux.ServeHTTP(w, r)
	})}
	go a.web.Serve(ln)
	return nil
}

// refresh drops cached answers here and in Windows after a change.
func (a *App) refresh() {
	a.dns.Flush()
	if a.opt.ManageOS {
		netcfg.FlushCache()
	}
}

func (a *App) valid(token string) bool {
	return subtle.ConstantTimeCompare([]byte(token), []byte(a.token)) == 1
}

// guard admits only our own window: it needs the token, and for changes also a
// header that other origins cannot send.
func (a *App) guard(f func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("X-Naqaa-Token")
		if c, err := r.Cookie(cookieName); err == nil && tok == "" {
			tok = c.Value
		}
		if !a.valid(tok) || r.Method != "GET" && r.Header.Get("X-Naqaa") == "" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		v, err := f(r)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err != nil {
			code := http.StatusBadRequest
			if err == errLocked {
				code = http.StatusLocked
			}
			w.WriteHeader(code)
			v = map[string]string{"error": err.Error()}
		}
		if v == nil {
			v = map[string]bool{"ok": true}
		}
		json.NewEncoder(w).Encode(v)
	}
}

func body(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20)).Decode(v)
}

// hello is the heartbeat of the browser extension. It is open to it without a
// token, and can do nothing but say that it exists.
func (a *App) hello(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Origin"), "chrome-extension://") && r.Header.Get("Sec-Fetch-Site") != "none" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	cut := func(s string) string {
		if len(s) > 20 {
			s = s[:20]
		}
		return s
	}
	a.mu.Lock()
	q := r.URL.Query()
	a.extension = &extInfo{Version: cut(q.Get("v")), Browser: cut(q.Get("b")), Privacy: q.Get("p") == "1", Seen: time.Now()}
	privacy, hide := a.cfg.Privacy, time.Since(a.hideSeen) < 90*time.Second
	a.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"privacy": privacy, "hide": hide})
}

func (a *App) apiLive(r *http.Request) (any, error) {
	var since uint64
	n := 60
	if r.URL.Query().Has("since") { // the tray icon does not send it
		a.mu.Lock()
		a.windowSeen = time.Now()
		a.mu.Unlock()
	}
	fmt.Sscan(r.URL.Query().Get("since"), &since)
	fmt.Sscan(r.URL.Query().Get("n"), &n)
	evs, seq := a.stats.since(since, min(max(n, 0), logSize))
	a.mu.Lock()
	rate := a.rate
	a.mu.Unlock()
	return map[string]any{"seq": seq, "events": evs, "today": a.stats.today(), "status": a.status(), "rx": rate[0], "tx": rate[1]}, nil
}

type status struct {
	Mode    string `json:"mode"` // on, paused, off, error
	Until   int64  `json:"until"`
	Problem string `json:"problem"`
}

func (a *App) status() status {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case !a.cfg.Enabled:
		return status{Mode: "off"}
	case a.netErr != "":
		return status{Mode: "error", Problem: a.netErr}
	case time.Now().Before(a.paused):
		return status{Mode: "paused", Until: a.paused.UnixMilli()}
	}
	return status{Mode: "on"}
}

type sourceView struct {
	Source
	listInfo
	On     bool   `json:"on"`
	Custom bool   `json:"custom"`
	URL    string `json:"url"`
}

// public is the configuration without the PIN.
func (a *App) public() Config {
	c := a.config()
	c.PIN = ""
	return c
}

// apiCheck tells what happens to an address and which list decides it.
func (a *App) apiCheck(r *http.Request) (any, error) {
	h := hostOnly(r.URL.Query().Get("host"))
	if !filter.ValidDomain(h) || !strings.Contains(h, ".") {
		return nil, errors.New("اكتب نطاقًا صحيحًا، مثل example.com")
	}
	v := a.dns.Policy().Engine.Check(h)
	return map[string]any{"host": h, "blocked": v.Blocked, "allowed": v.Allowed, "source": v.Source, "rule": v.Rule}, nil
}

// apiPrivate gives the private browser the same rules as everything else. Its
// names are looked up far away, where our DNS filter does not see them.
func (a *App) apiPrivate(r *http.Request) (any, error) {
	a.mu.Lock()
	if r.URL.Query().Get("for") == "hide" {
		a.hideSeen = time.Now()
	} else {
		a.windowSeen = time.Now() // it is open: no update by itself now
	}
	on := !a.cfg.NoPrivate
	a.mu.Unlock()
	p := a.dns.Policy()
	h := hostOnly(r.URL.Query().Get("host"))
	blocked, instead := false, ""
	if h != "" && !a.isPaused() {
		blocked = p.Engine.Check(h).Blocked
		if p.SafeSearch {
			instead = resolver.SafeSearch(h)
		}
	}
	return map[string]any{"on": on, "blocked": blocked, "instead": instead}, nil
}

func (a *App) state() map[string]any {
	locked := a.isLocked()
	hasPIN := a.config().PIN != ""
	c := a.public()
	st := a.status()
	pool := a.dns.Policy().Pool
	a.mu.Lock()
	defer a.mu.Unlock()
	lists := []sourceView{}
	for _, s := range Catalog {
		lists = append(lists, sourceView{Source: s, listInfo: a.lists[s.ID], On: c.Lists[s.ID]})
	}
	for _, u := range c.Custom {
		lists = append(lists, sourceView{Source: Source{ID: u.ID, Name: u.Name, Group: "custom"}, listInfo: a.lists[u.ID], On: c.Lists[u.ID], Custom: true, URL: u.URL})
	}
	var ext *extInfo
	if a.extension != nil && time.Since(a.extension.Seen) < 10*time.Minute {
		ext = a.extension
	}
	adapters := a.adapters
	if adapters == nil {
		adapters = []netcfg.Adapter{}
	}
	return map[string]any{
		"version": a.opt.Version, "status": st, "config": c, "rules": a.rules, "lists": lists,
		"services": Services, "providers": resolver.Providers, "adapters": adapters, "latency": pool.Latency(),
		"pin": hasPIN, "locked": locked, "update": a.update, "updating": a.updating, "extension": ext, "managed": a.opt.ManageOS, "os": runtime.GOOS,
	}
}

type note struct {
	Version string   `json:"version"`
	Date    string   `json:"date"`
	Items   []string `json:"items"`
}

// notes lists what changed, the newest version first.
func (a *App) notes() []note {
	out := []note{}
	if a.opt.Notes == nil {
		return out
	}
	files, _ := fs.Glob(a.opt.Notes, "notes/*.md")
	for _, f := range files {
		b, err := fs.ReadFile(a.opt.Notes, f)
		if err != nil {
			continue
		}
		n := note{Version: strings.TrimSuffix(path.Base(f), ".md"), Items: []string{}}
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			if t, ok := strings.CutPrefix(l, "- "); ok {
				n.Items = append(n.Items, t)
			} else if n.Date == "" {
				n.Date = l
			}
		}
		out = append(out, n)
	}
	slices.SortFunc(out, func(x, y note) int {
		if newer(x.Version, y.Version) {
			return -1
		}
		return 1
	})
	return out
}

func validate(c *Config) error {
	if h := c.Hours; h.From < 0 || h.From >= 24*60 || h.To < 0 || h.To >= 24*60 {
		return errors.New("وقت غير صالح")
	}
	var ups []string
	for _, id := range c.Upstreams {
		if _, ok := resolver.ProviderByID(id); (ok || id == "custom" && c.CustomDNS != "") && !slices.Contains(ups, id) {
			ups = append(ups, id)
		}
	}
	if len(ups) == 0 {
		return errors.New("اختر خادم DNS واحدًا على الأقل")
	}
	c.Upstreams = ups[:min(len(ups), 3)]
	if c.CustomDNS != "" {
		if _, err := customUpstream(c.CustomDNS); err != nil {
			return errors.New("اكتب عنوان IP مثل 1.1.1.1 أو رابطًا يبدأ بـ https://")
		}
		if ip := net.ParseIP(strings.TrimSpace(c.CustomDNS)); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
			return errors.New("هذا العنوان يرجع على جهازك نفسه")
		}
	}
	for d := range c.Rules {
		if !filter.ValidDomain(d) {
			return errors.New("نطاق غير صالح: " + d)
		}
	}
	if len(c.Custom) > 20 {
		return errors.New("الحد الأعلى 20 قائمة إضافية")
	}
	for i, u := range c.Custom {
		if err := checkListURL(u.URL); err != nil {
			return err
		}
		c.Custom[i].ID = customID(u.URL) // it becomes a file name, never trust it
	}
	return nil
}

func (a *App) apiConfig(r *http.Request) (any, error) {
	var p struct {
		Upstreams  []string        `json:"upstreams"`
		CustomDNS  *string         `json:"customDns"`
		Encrypted  *bool           `json:"encrypted"`
		SafeSearch *bool           `json:"safeSearch"`
		KeepLog    *bool           `json:"keepLog"`
		Hours      *Hours          `json:"hours"`
		Manual     *bool           `json:"manualUpdate"`
		NoPrivate  *bool           `json:"noPrivate"`
		Privacy    *bool           `json:"privacy"`
		Lists      map[string]bool `json:"lists"`
		Services   map[string]bool `json:"services"`
	}
	if err := body(r, &p); err != nil {
		return nil, err
	}
	err := a.change(func(c *Config) error {
		if p.CustomDNS != nil {
			c.CustomDNS = strings.TrimSpace(*p.CustomDNS)
		}
		if p.Upstreams != nil {
			c.Upstreams = p.Upstreams
		}
		if p.Encrypted != nil {
			c.Encrypted = *p.Encrypted
		}
		if p.SafeSearch != nil {
			c.SafeSearch = *p.SafeSearch
		}
		if p.KeepLog != nil {
			c.KeepLog = *p.KeepLog
		}
		if p.Hours != nil {
			c.Hours = *p.Hours
		}
		if p.Manual != nil {
			c.ManualUpdate = *p.Manual
		}
		if p.NoPrivate != nil {
			c.NoPrivate = *p.NoPrivate
		}
		if p.Privacy != nil {
			c.Privacy = *p.Privacy
		}
		for k, v := range p.Lists {
			if _, ok := c.Lists[k]; ok {
				c.Lists[k] = v
			}
		}
		for k, v := range p.Services {
			if slices.ContainsFunc(Services, func(s Service) bool { return s.ID == k }) {
				c.Services[k] = v
			}
		}
		return validate(c)
	})
	if err != nil {
		return nil, err
	}
	if p.KeepLog != nil {
		a.stats.setKeep(*p.KeepLog)
	}
	a.rebuild()
	if p.Lists != nil {
		go a.updateLists(false) // a list switched on for the first time
	}
	return a.state(), nil
}

func (a *App) apiRule(r *http.Request) (any, error) {
	var p struct{ Domain, Action string }
	if err := body(r, &p); err != nil {
		return nil, err
	}
	d := hostOnly(p.Domain)
	if !filter.ValidDomain(d) || !strings.Contains(d, ".") || net.ParseIP(d) != nil {
		return nil, errors.New("اكتب نطاقًا صحيحًا، مثل example.com")
	}
	err := a.change(func(c *Config) error {
		switch p.Action {
		case "block":
			c.Rules[d] = true
		case "allow":
			c.Rules[d] = false
		case "remove":
			delete(c.Rules, d)
		default:
			return errors.New("unknown action")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.rebuild()
	return a.state(), nil
}

func checkListURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("رابط القائمة لازم يبدأ بـ https://")
	}
	return nil
}

func customID(u string) string {
	h := fnv.New64a()
	h.Write([]byte(u))
	return fmt.Sprintf("custom-%x", h.Sum64())
}

func (a *App) apiCustom(r *http.Request) (any, error) {
	var p struct{ Name, URL, Remove string }
	if err := body(r, &p); err != nil {
		return nil, err
	}
	if p.Remove != "" {
		err := a.change(func(c *Config) error {
			c.Custom = slices.DeleteFunc(c.Custom, func(x Custom) bool { return x.ID == p.Remove })
			delete(c.Lists, p.Remove)
			return nil
		})
		if err != nil {
			return nil, err
		}
		a.rebuild()
		return a.state(), nil
	}
	p.URL = strings.TrimSpace(p.URL)
	if err := checkListURL(p.URL); err != nil {
		return nil, err
	}
	if p.Name = strings.TrimSpace(p.Name); p.Name == "" {
		u, _ := url.Parse(p.URL)
		p.Name = u.Host
	}
	n := Custom{customID(p.URL), p.Name, p.URL}
	if err := a.fetch(Source{ID: n.ID, URLs: []string{n.URL}}); err != nil {
		return nil, errors.New("تعذّرت إضافة القائمة: " + shorten(err))
	}
	err := a.change(func(c *Config) error {
		c.Custom = append(slices.DeleteFunc(c.Custom, func(x Custom) bool { return x.ID == n.ID }), n)
		c.Lists[n.ID] = true
		return validate(c)
	})
	if err != nil {
		return nil, err
	}
	a.rebuild()
	return a.state(), nil
}

type appConns struct {
	Process string   `json:"process"`
	Path    string   `json:"path"`
	Count   int      `json:"count"`
	Hosts   []string `json:"hosts"`
	Blocked bool     `json:"blocked"`
}

func (a *App) connections() (any, error) {
	cs, err := netcfg.Connections()
	if err != nil {
		return nil, err
	}
	blocked := a.config().Apps
	by := map[string]*appConns{}
	out := []*appConns{}
	for _, c := range cs {
		x := by[c.Path]
		if x == nil {
			x = &appConns{Process: c.Process, Path: c.Path, Hosts: []string{}, Blocked: slices.Contains(blocked, c.Path)}
			by[c.Path] = x
			out = append(out, x)
		}
		x.Count++
		h := a.dns.HostFor(c.IP)
		if h == "" {
			h = c.IP
		}
		if !slices.Contains(x.Hosts, h) && len(x.Hosts) < 12 {
			x.Hosts = append(x.Hosts, h)
		}
	}
	for _, p := range blocked { // a cut-off program has no connections, but must stay reachable here
		if by[p] == nil {
			out = append(out, &appConns{Process: p[strings.LastIndexByte(p, '\\')+1:], Path: p, Hosts: []string{}, Blocked: true})
		}
	}
	slices.SortStableFunc(out, func(x, y *appConns) int { return y.Count - x.Count })
	return out, nil
}

func (a *App) apiApp(r *http.Request) (any, error) {
	var p struct {
		Path  string
		Block bool
	}
	if err := body(r, &p); err != nil {
		return nil, err
	}
	if err := netcfg.SetAppBlocked(p.Path, p.Block); err != nil {
		return nil, err
	}
	return nil, a.change(func(c *Config) error {
		c.Apps = slices.DeleteFunc(c.Apps, func(s string) bool { return s == p.Path })
		if p.Block {
			c.Apps = append(c.Apps, p.Path)
		}
		return nil
	})
}
