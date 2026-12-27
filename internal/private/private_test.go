package private

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

// exit stands in for Tor: a SOCKS server that gives each user name its own IP
// address and sends every connection to one web server.
type exit struct {
	ln     net.Listener
	target string
	mu     sync.Mutex
	users  map[string]int
	asked  []string
}

func newExit(t *testing.T) *exit {
	e := &exit{users: map[string]int{}}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k := range r.Header {
			if strings.HasPrefix(k, "X-Forwarded") || k == "Via" || k == "Proxy-Connection" {
				t.Error("sent to the site:", k)
			}
		}
		fmt.Fprint(w, "site ", r.Host)
	}))
	t.Cleanup(site.Close)
	e.target = site.Listener.Addr().String()
	e.ln, _ = net.Listen("tcp", "127.0.0.1:0")
	t.Cleanup(func() { e.ln.Close() })
	go func() {
		for {
			c, err := e.ln.Accept()
			if err != nil {
				return
			}
			go e.serve(c)
		}
	}()
	return e
}

func (e *exit) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	get := func(n int) []byte { b := make([]byte, n); io.ReadFull(r, b); return b }
	get(int(get(2)[1]))
	c.Write([]byte{5, 2})
	user := string(get(int(get(2)[1])))
	get(int(get(1)[0]))
	c.Write([]byte{1, 0})
	kind := get(4)[3]
	host := ""
	switch kind {
	case 1:
		host = net.IP(get(4)).String()
	case 3:
		host = string(get(int(get(1)[0])))
	}
	port := binary.BigEndian.Uint16(get(2))
	e.mu.Lock()
	if e.users[user] == 0 {
		e.users[user] = len(e.users) + 1
	}
	n := e.users[user]
	e.asked = append(e.asked, fmt.Sprintf("%s:%d", host, port))
	e.mu.Unlock()
	c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	if host == "ip.test.example" {
		http.ReadRequest(r)
		b := fmt.Sprintf(`{"IsTor":true,"IP":"1.0.%d.7"}`, n)
		fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%s", len(b), b)
		return
	}
	up, err := net.Dial("tcp", e.target)
	if err != nil {
		return
	}
	defer up.Close()
	go io.Copy(up, r)
	io.Copy(c, up)
}

func start(t *testing.T, check func(string) Verdict) (*Proxy, *http.Client) {
	checkIP = "http://ip.test.example/"
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "geoip"), []byte("# a comment\n16777216,16777471,AU\n16777472,16778239,CN\n"), 0o600)
	p, err := Start(Options{Data: dir, GeoIP: dir, Check: check, Page: fstest.MapFS{"private.html": {Data: []byte("the start page")}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	u, _ := url.Parse("http://" + p.Addr())
	return p, &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}, Timeout: 10 * time.Second}
}

func get(t *testing.T, c *http.Client, u string) (int, string) {
	r, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func TestOfflineWithoutTor(t *testing.T) {
	p, c := start(t, nil)
	if code, _ := get(t, c, "http://example.com/"); code != 502 {
		t.Error("a page opened without Tor:", code)
	}
	if code, body := get(t, c, "http://naqaa.localhost/"); code != 200 || body != "the start page" {
		t.Error(code, body)
	}
	e := newExit(t)
	p.Ready(e.ln.Addr().String())
	if code, _ := get(t, c, "http://example.com/"); code != 200 {
		t.Error("offline with Tor:", code)
	}
	p.Fail("gone")
	if code, _ := get(t, c, "http://example.com/"); code != 502 {
		t.Error("a page opened after Tor ended:", code)
	}
}

func TestChange(t *testing.T) {
	p, c := start(t, nil)
	e := newExit(t)
	p.Ready(e.ln.Addr().String())
	a := p.Snapshot()
	if a.Phase != "ready" || a.IP != "1.0.1.7" || a.Country != "CN" || a.Until == 0 {
		t.Fatalf("%+v", a)
	}
	// A tunnel in use survives the automatic change but not the button.
	open := func() (net.Conn, *bufio.Reader) {
		n, err := net.Dial("tcp", p.Addr())
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(n, "CONNECT example.com:443 HTTP/1.1\r\nHost: example.com:443\r\n\r\n")
		r := bufio.NewReader(n)
		if l, _ := r.ReadString('\n'); !strings.Contains(l, "200") {
			t.Fatal(l)
		}
		r.ReadString('\n')
		return n, r
	}
	works := func(n net.Conn, r *bufio.Reader) bool {
		n.SetDeadline(time.Now().Add(2 * time.Second))
		fmt.Fprint(n, "GET / HTTP/1.1\r\nHost: example.com\r\n\r\n")
		res, err := http.ReadResponse(r, nil)
		if err != nil {
			return false
		}
		io.Copy(io.Discard, res.Body)
		return true
	}
	n, r := open()
	defer n.Close()
	p.Change(false)
	if !works(n, r) {
		t.Error("the automatic change cut a connection in use")
	}
	if b := p.Snapshot(); b.IP == a.IP || b.IP == "" {
		t.Error("the address stayed", b.IP)
	}
	p.Change(true)
	if works(n, r) {
		t.Error("the button left an old connection open")
	}
	get(t, c, "http://example.com/")
}

func TestRules(t *testing.T) {
	p, c := start(t, func(h string) Verdict {
		switch h {
		case "ads.example.com":
			return Verdict{Blocked: true}
		case "www.google.com":
			return Verdict{Instead: "forcesafesearch.google.com"}
		}
		return Verdict{}
	})
	e := newExit(t)
	p.Ready(e.ln.Addr().String())
	for _, h := range []string{"ads.example.com", "127.0.0.1:47653", "192.168.1.1", "[::1]", "2130706433", "0x7f.1", "router", "printer.local", "x.localhost", "169.254.1.1"} {
		if code, _ := get(t, c, "http://"+h+"/"); code != 403 {
			t.Errorf("%s answered %d", h, code)
		}
	}
	if p.Snapshot().Blocked != 1 {
		t.Error("blocked:", p.Snapshot().Blocked)
	}
	if _, body := get(t, c, "http://www.google.com/"); body != "site www.google.com" {
		t.Error(body)
	}
	if last := e.asked[len(e.asked)-1]; last != "forcesafesearch.google.com:80" {
		t.Error("safe search went to", last)
	}
}

func TestStartPageAPI(t *testing.T) {
	p, c := start(t, nil)
	p.Ready(newExit(t).ln.Addr().String())
	ask := func(method, path, body string, header bool) (int, State) {
		r, _ := http.NewRequest(method, "http://naqaa.localhost/api/"+path, strings.NewReader(body))
		if header {
			r.Header.Set("X-Naqaa", "1")
		}
		res, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var s State
		json.NewDecoder(res.Body).Decode(&s)
		return res.StatusCode, s
	}
	if code, _ := ask("POST", "new", "", false); code != 403 {
		t.Error("another site can change the address")
	}
	if _, s := ask("POST", "minutes", `{"minutes":0}`, true); s.Minutes != 0 || s.Until != 0 {
		t.Errorf("%+v", s)
	}
	if code, _ := ask("POST", "minutes", `{"minutes":7}`, true); code != 400 {
		t.Error("an unknown choice was accepted")
	}
	before := p.Snapshot().IP
	if _, s := ask("POST", "new", "", true); s.Phase == "" {
		t.Error("no state")
	}
	for range 100 {
		if s := p.Snapshot(); s.Phase == "ready" && s.IP != before {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the button did nothing")
}

func TestFollow(t *testing.T) {
	p, _ := start(t, nil)
	e := newExit(t)
	p.follow(strings.NewReader("Dec 27 10:00:00.000 [notice] Opened Socks listener connection (ready) on " + e.ln.Addr().String() + "\nDec 27 10:00:01.000 [notice] Bootstrapped 45% (requesting_descriptors): x\n"))
	if s := p.Snapshot(); s.Progress != 45 || s.Phase != "starting" {
		t.Errorf("%+v", s)
	}
}
